// Package logfile opens existing application output files. It never reads
// the output itself or changes how the supervisor writes to it.
package logfile

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/winargs"
	"golang.org/x/sys/windows"
)

func Configured(path string) bool {
	return path != "" && !strings.EqualFold(path, "NUL") && !strings.EqualFold(filepath.FromSlash(path), `\\.\NUL`)
}

// Select falls back only for an unconfigured stream. A missing stdout file
// must never silently open a different log.
func Select(c config.Config, stream string) (string, string, error) {
	if stream == "" {
		switch {
		case Configured(c.Stdout):
			stream = "stdout"
		case Configured(c.Stderr):
			stream = "stderr"
		default:
			return "", "", errors.New("任务未配置标准输出或标准错误文件")
		}
	}
	var path string
	switch stream {
	case "stdout":
		path = c.Stdout
	case "stderr":
		path = c.Stderr
	default:
		return "", "", errors.New("未知输出流")
	}
	if !Configured(path) {
		return "", "", fmt.Errorf("任务未配置 %s 文件", stream)
	}
	return path, stream, nil
}

func checkFile(path string) error {
	if !Configured(path) || !filepath.IsAbs(path) || config.IsSpecialPath(path) {
		return errors.New("请选择普通日志文件，不支持设备或管道")
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("日志文件不存在，请检查路径或确认程序已写入日志：%s", path)
	}
	if err != nil {
		return fmt.Errorf("检查日志文件: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("日志路径不是普通文件：%s", path)
	}
	return nil
}

// An empty command selects the GUI. Never look up the system fallback on PATH.
func editorFor(gui bool, editor, systemDir string) string {
	if gui {
		return ""
	}
	if editor = strings.TrimSpace(editor); editor != "" {
		return editor
	}
	if edit := filepath.Join(systemDir, "edit.exe"); systemDir != "" && regularFile(edit) {
		return edit
	}
	return ""
}

// OpenCLI uses the caller's editor and terminal, never the task's environment.
// An explicitly configured command that fails must surface its error.
func OpenCLI(path string, gui bool) error {
	dir, _ := windows.GetSystemDirectory()
	editor := editorFor(gui, os.Getenv("EDITOR"), dir)
	if editor == "" {
		return OpenDefault(0, path)
	}
	if err := checkFile(path); err != nil {
		return err
	}
	cmd, err := editorCommand(editor, path)
	if err != nil {
		return fmt.Errorf("解析编辑器命令，请检查 EDITOR: %w", err)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("运行编辑器: %w", err)
	}
	return nil
}

func editorCommand(editor, path string) (*exec.Cmd, error) {
	// Accept a bare absolute file name with spaces as well as a quoted
	// executable followed by Windows command-line arguments.
	args := []string{editor}
	if !filepath.IsAbs(editor) || !regularFile(editor) {
		var err error
		args, err = winargs.Parse(editor)
		if err != nil {
			return nil, err
		}
	}
	if len(args) == 0 || args[0] == "" {
		return nil, errors.New("编辑器路径为空")
	}
	exe, err := exec.LookPath(args[0])
	if err != nil {
		return nil, err
	}
	args = append(args[1:], path)
	switch strings.ToLower(filepath.Ext(exe)) {
	case ".cmd", ".bat":
		return batchEditor(exe, args)
	default:
		return exec.Command(exe, args...), nil
	}
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// Some Windows editor launchers (notably code.cmd) are batch scripts.
// Quote every argument, disable delayed expansion and expand placeholders
// once so even a file named "%TEMP% & more.log" stays a literal argument.
func batchEditor(exe string, args []string) (*exec.Cmd, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(filepath.Join(dir, "cmd.exe"))
	cmd.Env = os.Environ()
	var line strings.Builder
	line.WriteString(`cmd.exe /d /v:off /s /c "`)
	for i, arg := range append([]string{exe}, args...) {
		if strings.ContainsAny(arg, "\"\r\n") {
			return nil, errors.New("批处理编辑器的参数不能包含双引号或换行")
		}
		if i > 0 {
			line.WriteByte(' ')
		}
		key := fmt.Sprintf("BACKRUN_EDITOR_ARG_%d", i)
		cmd.Env = append(cmd.Env, key+"="+arg)
		line.WriteString(`"%` + key + `%"`)
	}
	line.WriteByte('"')
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: line.String()}
	return cmd, nil
}
