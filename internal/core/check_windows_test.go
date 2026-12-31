package core

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/scheduler"
	"golang.org/x/sys/windows"
)

func taskForCheck(t *testing.T) scheduler.Task {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return scheduler.Task{Name: "检查任务", Command: exe, State: "Ready", Config: config.Config{
		Executable: exe, Arguments: []string{"hidden-argument"},
		Environment: []config.EnvVar{{Name: "MODE", Value: "hidden-value"}},
	}}
}

func checkLevels(t *testing.T, task scheduler.Task, exceptions map[string]string) []CheckResult {
	t.Helper()
	results, err := Check(task, false)
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{"definition", "supervisor", "executable", "working-directory", "stdin", "stdout", "stderr"}
	if len(results) != len(keys) {
		t.Fatalf("unexpected results: %+v", results)
	}
	for i, key := range keys {
		want := "ok"
		if level, ok := exceptions[key]; ok {
			want = level
		}
		if r := results[i]; r.Key != key || r.Level != want || r.Message == "" {
			t.Errorf("expected %s %s, got %+v", key, want, r)
		}
	}
	b, err := json.Marshal(results)
	if err != nil || bytes.Contains(b, []byte("hidden-")) {
		t.Fatal("invalid check output or exposed private data")
	}
	return results
}

func TestCheckDefaults(t *testing.T) {
	task := taskForCheck(t)
	task.Config.Stdin, task.Config.Stdout = "nul", `\\.\NUL`
	results := checkLevels(t, task, nil)
	if results[3].Path != filepath.Dir(task.Config.Executable) {
		t.Error("default working directory lost")
	}
	for _, r := range results[4:] {
		if r.Path != "NUL" {
			t.Errorf("unexpected stream: %+v", r)
		}
	}
	task.Config.Environment[0].Value = "hidden-\x00"
	checkLevels(t, task, map[string]string{"definition": "error"})
}

func TestCheckDemandStartDisabled(t *testing.T) {
	task := taskForCheck(t)
	task.DemandStartDisabled = true
	msg := i18n.Text()
	report := CheckAll([]scheduler.Task{task}, 0)
	if report.Warnings != 1 || report.Errors != 0 || len(report.Tasks) != 1 ||
		report.Tasks[0].Level != "warning" || !strings.Contains(report.Tasks[0].Summary(), msg.AppDemandStartDisabled) {
		t.Fatalf("all-task check lost demand-start warning: %+v", report)
	}
	for state, reason := range map[string]string{"Ready": "", "Running": "", "Disabled": msg.AppCheckDisabled, "Unknown": msg.AppCheckUnknown} {
		task.State = state
		results := checkLevels(t, task, map[string]string{"definition": "warning"})
		if !strings.Contains(results[0].Message, msg.AppDemandStartDisabled) || !strings.Contains(results[0].Message, reason) {
			t.Errorf("%s: lost definition warning: %+v", state, results[0])
		}
	}
	task.Name = ""
	checkLevels(t, task, map[string]string{"definition": "error"})
}

func TestCheckMissingAndWrongTypes(t *testing.T) {
	task := taskForCheck(t)
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	file := task.Command
	task.State = "Disabled"
	task.Command = missing
	task.Config.Executable = dir
	task.Config.WorkingDirectory = file
	task.Config.Stdin = missing
	task.Config.Stdout = filepath.Join(missing, "output.log")
	task.Config.Stderr = dir
	checkLevels(t, task, map[string]string{
		"definition": "warning", "supervisor": "error", "executable": "error",
		"working-directory": "error", "stdin": "error", "stdout": "error", "stderr": "error",
	})
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("check created files or directories: %v, %v", entries, err)
	}
	task.State, task.Command = "Ready", file
	task.Config = config.Config{Executable: missing}
	checkLevels(t, task, map[string]string{"executable": "error"})
}

func TestCheckStreamsAndDifferentSupervisor(t *testing.T) {
	task := taskForCheck(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "测试 文件")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	task.Command = file
	task.Config.Stdin, task.Config.Stdout = file, file
	task.Config.Stderr = filepath.Join(dir, "unused.log")
	checkLevels(t, task, map[string]string{"supervisor": "warning"})
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("check created output: %v, %v", entries, err)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "keep" {
		t.Errorf("check changed output: %q, %v", b, err)
	}
}

func TestCheckLockedStreams(t *testing.T) {
	task := taskForCheck(t)
	// Create and lock in a single call so other processes cannot open
	// the test file before our exclusive handle is in place.
	file := filepath.Join(t.TempDir(), "locked.bin")
	task.Config.Stdin, task.Config.Stdout = file, file
	p, err := windows.UTF16PtrFromString(file)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	results := checkLevels(t, task, map[string]string{"stdin": "error", "stdout": "error"})
	if !strings.Contains(results[5].Message, "共享") {
		t.Errorf("missing sharing diagnostic: %+v", results[5])
	}
}

func TestCheckSkipsDevices(t *testing.T) {
	for _, path := range []string{`\\.\pipe\demo`, `//./pipe/name`, `\\server\PiPe\demo`, `\\.\PhysicalDrive0`, `D:\abc\COM1`, `D:\CON`} {
		if !config.IsSpecialPath(path) {
			t.Errorf("would probe %q", path)
		}
	}
	for _, path := range []string{`D:\`, `D:\abc\com.log`, `\\server\files\dir\x.txt`} {
		if config.IsSpecialPath(path) {
			t.Errorf("would skip %q", path)
		}
	}
}

func TestPreviewSkipsNetwork(t *testing.T) {
	task := taskForCheck(t)
	task.Config.Executable = `\\server\share\app.exe`
	task.Config.Stdout = "//server/share/app.log"
	results, err := Check(task, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{2, 3, 5} {
		if r := results[i]; r.Level != "warning" || !strings.Contains(r.Message, "跳过") {
			t.Errorf("expected preview to skip network path: %+v", r)
		}
	}
}

func TestCheckRotation(t *testing.T) {
	task := taskForCheck(t)
	task.Config.LogTimestamp = "stdout"
	checkLevels(t, task, map[string]string{"stdout": "warning"})
	task.Config.LogRotate = "online"
	task.Config.Stdout = filepath.Join(t.TempDir(), "output")
	checkLevels(t, task, nil)
	if _, err := os.Stat(task.Config.Stdout); !os.IsNotExist(err) {
		t.Fatalf("check created a file: %v", err)
	}
	path, err := windows.UTF16PtrFromString(task.Config.Stdout)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(path, windows.FILE_APPEND_DATA, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	checkLevels(t, task, map[string]string{"stdout": "error"})
	task.State = "Running"
	checkLevels(t, task, nil)
}
