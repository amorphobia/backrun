package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
	"golang.org/x/sys/windows"
)

// CheckResult deliberately excludes target arguments and environment values.
type CheckResult struct {
	Key     string `json:"key"`
	Level   string `json:"level"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

var checkLabels = map[string]string{
	"definition": "任务定义", "supervisor": "监管程序", "executable": "目标程序",
	"working-directory": "工作目录", "stdin": "标准输入", "stdout": "标准输出", "stderr": "标准错误",
	"runtime": "运行实例", "config": "配置状态", "version": "监管版本",
}

func (r CheckResult) Label() string { return checkLabels[r.Key] }

func (r CheckResult) LevelText() string { return checkLevelText(r.Level) }

func checkLevelText(level string) string {
	switch level {
	case "ok":
		return "正常"
	case "notice":
		return "提示"
	case "warning":
		return "警告"
	case "error":
		return "错误"
	}
	return "未知"
}

func CountCheckIssues(checks []CheckResult) (errors, warnings int) {
	for _, item := range checks {
		switch item.Level {
		case "error":
			errors++
		case "warning":
			warnings++
		}
	}
	return
}

// Check examines the saved definition or an import preview. Previewing XML
// should not initiate connections to shares named by the document.
func Check(t scheduler.Task, preview bool) ([]CheckResult, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	self, err := os.Stat(exe)
	if err != nil {
		return nil, fmt.Errorf("检查当前监管程序: %w", err)
	}
	c := t.Config
	for _, p := range []*string{&c.Stdin, &c.Stdout, &c.Stderr} {
		if strings.EqualFold(*p, "NUL") || strings.EqualFold(*p, `\\.\NUL`) {
			*p = ""
		}
	}
	def := CheckResult{Key: "definition", Level: "ok", Message: "配置有效"}
	if config.ValidateName(t.Name) != nil || c.Validate() != nil {
		def.Level, def.Message = "error", "任务名称或配置无效"
	} else if t.State == "Disabled" {
		def.Level, def.Message = "warning", "计划任务已禁用"
	} else if t.State == "Unknown" {
		def.Level, def.Message = "warning", "调度器状态未知"
	}
	probe := func(key, path string) CheckResult {
		if preview && strings.HasPrefix(filepath.FromSlash(path), `\\`) {
			return CheckResult{key, "warning", path, "预览时跳过网络或设备路径"}
		}
		return checkPath(key, path, self)
	}
	return []CheckResult{
		def,
		probe("supervisor", t.Command),
		probe("executable", c.Executable),
		probe("working-directory", c.Directory()),
		probe("stdin", c.Stdin),
		probe("stdout", c.Stdout),
		probe("stderr", c.Stderr),
	}, nil
}

func checkPath(key, path string, self os.FileInfo) CheckResult {
	output := key == "stdout" || key == "stderr"
	if (key == "stdin" || output) && path == "" {
		return CheckResult{key, "ok", "NUL", "使用空设备"}
	}
	if !filepath.IsAbs(path) {
		return CheckResult{key, "error", path, "需要绝对路径"}
	}
	if config.IsSpecialPath(path) {
		return CheckResult{key, "warning", path, "跳过设备或特殊路径检查"}
	}
	info, err := os.Stat(path)
	if output && errors.Is(err, os.ErrNotExist) {
		parent, err := os.Stat(filepath.Dir(path))
		if err != nil {
			return CheckResult{key, "error", path, "父目录" + accessFailure(err)}
		}
		if !parent.IsDir() {
			return CheckResult{key, "error", path, "父路径不是目录"}
		}
		return CheckResult{key, "ok", path, "文件尚未创建，仅确认父目录存在"}
	}
	if err != nil {
		return CheckResult{key, "error", path, accessFailure(err)}
	}
	if key == "working-directory" {
		if !info.IsDir() {
			return CheckResult{key, "error", path, "需要目录"}
		}
		return CheckResult{key, "ok", path, "目录存在"}
	}
	if !info.Mode().IsRegular() {
		return CheckResult{key, "error", path, "需要普通文件"}
	}
	if key == "supervisor" && !os.SameFile(info, self) {
		return CheckResult{key, "warning", path, "已注册的监管程序与当前 Backrun 是不同文件"}
	}
	if key == "supervisor" || key == "executable" {
		return CheckResult{key, "ok", path, "文件存在"}
	}
	if err := probeStream(path, output); err != nil {
		return CheckResult{key, "error", path, accessFailure(err)}
	}
	if output {
		return CheckResult{key, "ok", path, "可追加"}
	}
	return CheckResult{key, "ok", path, "可读取"}
}

// Match the supervisor's access and sharing flags, but never create,
// truncate, read or write a file, even if it disappeared after Stat.
func probeStream(path string, output bool) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	access := uint32(windows.GENERIC_READ)
	if output {
		access = windows.FILE_APPEND_DATA | windows.SYNCHRONIZE
	}
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	h, err := windows.CreateFile(p, access, share, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	return windows.CloseHandle(h)
}

func accessFailure(err error) string {
	var code syscall.Errno
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "不存在"
	case errors.Is(err, os.ErrPermission):
		return "访问被拒绝"
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION), errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return "文件被占用，共享冲突"
	case errors.As(err, &code):
		return fmt.Sprintf("无法访问（Win32 %d）", code)
	default:
		return "无法访问"
	}
}
