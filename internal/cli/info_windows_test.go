package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
	"golang.org/x/sys/windows"
)

func TestInfoDefaults(t *testing.T) {
	task := scheduler.Task{
		Name: "服务 A", Command: "D:\\Tools\\backrun.exe", State: "Ready",
		Config: config.Config{Executable: "D:\\App\\worker.exe"},
	}
	var out bytes.Buffer
	if err := info(&out, task, true); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name": "服务 A", "description": "", "state": "Ready", "autostart": false,
		"executable": "D:\\App\\worker.exe", "arguments": []any{}, "workingDirectory": "D:\\App",
		"environment": []any{},
		"stdin":       "NUL", "stdout": "NUL", "stderr": "NUL", "restart": "never", "restartDelay": "5s",
		"lastRun": nil, "lastResult": nil, "supervisor": "D:\\Tools\\backrun.exe", "taskPath": "\\Backrun\\服务 A",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("info returned %+v, want %+v", got, want)
	}
	out.Reset()
	if err := info(&out, task, false); err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{"启动参数    （无）", "上次运行    未知", "上次结果    未知", "重启延迟    5s"} {
		if !strings.Contains(out.String(), row) {
			t.Errorf("missing %q in %q", row, out.String())
		}
	}
}

func TestInfoSavedSettings(t *testing.T) {
	code := uint32(0xE0000068)
	args := []string{"a\"b", "", "a b", "c d\\", "a\tb", "路径", "--help", "--"}
	task := scheduler.Task{
		Name: "worker", State: "Running", Command: "D:\\tools\\old.exe",
		LastRun: "2026-12-25 09:30:00", LastResult: &code,
		Config: config.Config{
			Description: "第一行\n第二行", Autostart: true, Executable: "D:\\worker.exe", Arguments: slices.Clone(args),
			WorkingDirectory: "D:\\work dir", Stdin: "D:\\in", Stdout: "D:\\out", Stderr: "D:\\err",
			Restart: "on-failure", RestartDelay: "5000ms",
		},
	}
	var out bytes.Buffer
	if err := info(&out, task, false); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, s := range []string{"\"第一行\\n第二行\"", "3758096488 (0xE0000068)", "D:\\tools\\old.exe", "on-failure", "5000ms"} {
		if !strings.Contains(text, s) {
			t.Errorf("missing %q in %q", s, text)
		}
	}
	_, rest, ok := strings.Cut(text, "启动参数    ")
	line, _, _ := strings.Cut(rest, "\n")
	argv, err := windows.DecomposeCommandLine("worker.exe " + line)
	if !ok || err != nil || !slices.Equal(argv, append([]string{"worker.exe"}, args...)) {
		t.Fatalf("argument round trip: %q, %v", argv, err)
	}
	out.Reset()
	if err := info(&out, task, true); err != nil {
		t.Fatal(err)
	}
	var got taskInfo
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Description != task.Config.Description || !got.Autostart || !slices.Equal(got.Arguments, args) ||
		got.WorkingDirectory != task.Config.WorkingDirectory || got.Stdin != task.Config.Stdin ||
		got.Stdout != task.Config.Stdout || got.Stderr != task.Config.Stderr || got.Restart != "on-failure" ||
		got.RestartDelay != "5000ms" || got.LastRun == nil || *got.LastRun != "2026-12-25T09:30:00" ||
		got.LastResult == nil || *got.LastResult != code {
		t.Fatalf("unexpected info: %s", out.String())
	}
}

func TestInfoWriteError(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	r.Close()
	for _, asJSON := range []bool{false, true} {
		if err := info(w, scheduler.Task{}, asJSON); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("JSON=%t: closed pipe returned %v", asJSON, err)
		}
	}
}
