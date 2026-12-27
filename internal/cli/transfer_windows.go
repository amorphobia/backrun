package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/scheduler"
	"golang.org/x/sys/windows"
)

func exportTask(r Request, t scheduler.Task, out io.Writer) error {
	data, err := config.EncodeExport(t.Name, t.Config)
	if err != nil {
		return err
	}
	if r.File == "-" {
		_, err = out.Write(data)
		return err
	}
	if err := saveExport(r.File, data, r.Force); err != nil {
		return fmt.Errorf("导出到 %q 失败: %w", r.File, err)
	}
	_, err = fmt.Fprintf(out, "已将 %s 导出到 %s\n", t.Name, r.File)
	return err
}

// Publish a complete file in one move. The default move also fails if
// another writer created the destination while we were writing.
func saveExport(path string, data []byte, force bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".backrun-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	from, err := windows.UTF16PtrFromString(f.Name())
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	var flags uint32
	if force {
		flags = windows.MOVEFILE_REPLACE_EXISTING
	}
	err = windows.MoveFileEx(from, to, flags)
	if !force && errors.Is(err, os.ErrExist) {
		return errors.New("文件已存在，如需覆盖请使用 --force")
	}
	return err
}

func readImport(file string, in io.Reader) (string, config.Config, error) {
	var base string
	if file == "-" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", config.Config{}, err
		}
		base = cwd
	} else {
		path, err := filepath.Abs(file)
		if err != nil {
			return "", config.Config{}, err
		}
		f, err := os.Open(path)
		if err != nil {
			return "", config.Config{}, err
		}
		defer f.Close()
		base, in = filepath.Dir(path), f
	}
	// Bound memory even for a pipe with no EOF. Never decode a truncated file.
	const maxSize = 16 << 20
	data, err := io.ReadAll(io.LimitReader(in, maxSize+1))
	if err != nil {
		return "", config.Config{}, fmt.Errorf("读取 XML 失败: %w", err)
	}
	if len(data) > maxSize {
		return "", config.Config{}, errors.New("单个任务的 XML 不能超过 16 MiB")
	}
	return config.DecodeExport(data, base)
}

func importTask(r Request, in io.Reader, out io.Writer) error {
	name, c, err := readImport(r.File, in)
	if err != nil {
		return err
	}
	task, err := core.Import(cmp.Or(r.Name, name), c, r.Replace, r.DryRun)
	if err != nil {
		return err
	}
	action := "新建"
	if r.Replace {
		action = "替换"
	}
	if r.DryRun {
		if err := previewImport(out, task, action); err != nil {
			return err
		}
		// Files may be deployed after registration. Keep runtime findings
		// advisory, distinct from definition errors and task conflicts.
		report, err := inspectTask(task, true)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintln(out, "\n运行条件（仅供参考，不影响导入）"); err != nil {
			return err
		}
		return report.writeText(out, true)
	}
	_, err = fmt.Fprintf(out, "已%s任务 %s\n", action, task.Name)
	return err
}

func previewImport(out io.Writer, t scheduler.Task, action string) error {
	item := describeTask(t)
	_, err := fmt.Fprintf(out, `导入预览    将%s任务（未写入）
任务名称    %s
任务说明    %s
登录自启    %t
程序路径    %s
启动参数    %d 个
工作目录    %s
环境变量    %s
标准输入    %s
标准输出    %s
标准错误    %s
重启策略    %s
重启延迟    %s
监管程序    %s
计划任务    %s
`, action, item.Name, cmp.Or(singleLine(item.Description), "（无）"), item.Autostart,
		item.Executable, len(item.Arguments), item.WorkingDirectory, envText(item.Environment),
		item.Stdin, item.Stdout, item.Stderr, item.Restart, item.RestartDelay,
		item.Supervisor, item.TaskPath)
	return err
}
