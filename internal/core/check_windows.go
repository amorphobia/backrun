package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/logfile"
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

func (r CheckResult) Label() string {
	m := i18n.Text()
	switch r.Key {
	case "definition":
		return m.AppLabelDefinition
	case "supervisor":
		return m.AppLabelSupervisor
	case "executable":
		return m.AppLabelExecutable
	case "working-directory":
		return m.AppLabelDirectory
	case "stdin":
		return m.AppLabelStdin
	case "stdout":
		return m.AppLabelStdout
	case "stderr":
		return m.AppLabelStderr
	case "runtime":
		return m.AppLabelRuntime
	case "config":
		return m.AppLabelConfig
	case "version":
		return m.AppLabelVersion
	}
	return ""
}

func (r CheckResult) LevelText() string { return checkLevelText(r.Level) }

func checkLevelText(level string) string {
	switch level {
	case "ok":
		return i18n.Text().AppLevelOK
	case "notice":
		return i18n.Text().AppLevelNotice
	case "warning":
		return i18n.Text().AppLevelWarning
	case "error":
		return i18n.Text().AppLevelError
	}
	return i18n.Text().AppUnknown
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
		return nil, fmt.Errorf(i18n.Text().AppCheckCurrent, err)
	}
	c := t.Config
	for _, p := range []*string{&c.Stdin, &c.Stdout, &c.Stderr} {
		if config.IsNullStream(*p) {
			*p = ""
		}
	}
	def := CheckResult{Key: "definition", Level: "ok", Message: i18n.Text().AppCheckValid}
	if config.ValidateName(t.Name) != nil || c.Validate() != nil {
		def.Level, def.Message = "error", i18n.Text().AppCheckInvalid
	} else if t.State == "Disabled" {
		def.Level, def.Message = "warning", i18n.Text().AppCheckDisabled
	} else if t.State == "Unknown" {
		def.Level, def.Message = "warning", i18n.Text().AppCheckUnknown
	}
	if t.DemandStartDisabled && def.Level != "error" {
		if def.Level == "warning" {
			def.Message += " · " + i18n.Text().AppDemandStartDisabled
		} else {
			def.Level, def.Message = "warning", i18n.Text().AppDemandStartDisabled
		}
	}
	rotate := c.RotationMode() != "off"
	noFiles := c.Stdout == "" && c.Stderr == ""
	probe := func(key, path string) CheckResult {
		if preview && strings.HasPrefix(filepath.FromSlash(path), `\\`) {
			return CheckResult{key, "warning", path, i18n.Text().AppCheckPreview}
		}
		if path == "" && (key == "stdout" || key == "stderr") &&
			(c.TimestampMode() == key || noFiles && (rotate || c.TimestampMode() == "both")) {
			return CheckResult{key, "warning", "NUL", i18n.Text().AppCheckLogNUL}
		}
		return checkPath(key, path, self, rotate, &t)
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

func checkPath(key, path string, self os.FileInfo, rotate bool, task *scheduler.Task) CheckResult {
	output := key == "stdout" || key == "stderr"
	if (key == "stdin" || output) && path == "" {
		return CheckResult{key, "ok", "NUL", i18n.Text().AppCheckNUL}
	}
	if !filepath.IsAbs(path) {
		return CheckResult{key, "error", path, i18n.Text().AppCheckAbsolute}
	}
	if config.IsSpecialPath(path) {
		return CheckResult{key, "warning", path, i18n.Text().AppCheckDevice}
	}
	info, err := os.Stat(path)
	if output && errors.Is(err, os.ErrNotExist) {
		parent, err := os.Stat(filepath.Dir(path))
		if err != nil {
			return CheckResult{key, "error", path, fmt.Sprintf(i18n.Text().AppCheckParent, accessFailure(err))}
		}
		if !parent.IsDir() {
			return CheckResult{key, "error", path, i18n.Text().AppCheckParentInvalid}
		}
		return CheckResult{key, "ok", path, i18n.Text().AppCheckMissingOutput}
	}
	if err != nil {
		return CheckResult{key, "error", path, accessFailure(err)}
	}
	if key == "working-directory" {
		if !info.IsDir() {
			return CheckResult{key, "error", path, i18n.Text().AppCheckDirectory}
		}
		return CheckResult{key, "ok", path, i18n.Text().AppCheckDirectoryExists}
	}
	if !info.Mode().IsRegular() {
		return CheckResult{key, "error", path, i18n.Text().AppCheckFile}
	}
	if key == "supervisor" && !os.SameFile(info, self) {
		return CheckResult{key, "warning", path, i18n.Text().AppCheckOtherSupervisor}
	}
	if key == "supervisor" || key == "executable" {
		return CheckResult{key, "ok", path, i18n.Text().AppCheckFileExists}
	}
	if output && rotate {
		err = logfile.Probe(path)
	} else {
		err = probeStream(path, output)
	}
	if err != nil {
		if output && task.State == "Running" && errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			// The running instance may own this file exclusively, even if
			// rotation has just been disabled in the saved configuration.
			owned := rotate
			if runtime := Runtime(*task); runtime != nil {
				owned = (rotate || slices.Contains(runtime.ChangedKeys, "log-rotate")) &&
					!slices.Contains(runtime.ChangedKeys, key) && runtime.Phase != instance.Waiting
			}
			if owned {
				return CheckResult{key, "ok", path, i18n.Text().AppCheckLogInUse}
			}
		}
		if output && rotate && errors.Is(err, windows.ERROR_NOT_SUPPORTED) {
			return CheckResult{key, "error", path, i18n.Text().AppCheckLogLink}
		}
		return CheckResult{key, "error", path, accessFailure(err)}
	}
	if output {
		return CheckResult{key, "ok", path, i18n.Text().AppCheckAppend}
	}
	return CheckResult{key, "ok", path, i18n.Text().AppCheckRead}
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
		return i18n.Text().AppAccessMissing
	case errors.Is(err, os.ErrPermission):
		return i18n.Text().AppAccessDenied
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION), errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return i18n.Text().AppAccessBusy
	case errors.As(err, &code):
		return fmt.Sprintf(i18n.Text().AppAccessCode, code)
	default:
		return i18n.Text().AppAccessFailed
	}
}
