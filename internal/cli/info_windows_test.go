package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/instance"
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
		"name": "服务 A", "description": "", "state": "Ready", "autostart": false, "autostartDelay": "0s",
		"executable": "D:\\App\\worker.exe", "arguments": []any{}, "workingDirectory": "D:\\App",
		"environment": []any{},
		"stdin":       "NUL", "stdout": "NUL", "stderr": "NUL", "restart": "never", "restartDelay": "5s",
		"logTimestamp": "off", "logRotate": "off", "logRotateSize": "50MiB", "logRotateInterval": "off", "logRotateKeep": float64(0),
		"restartMaxDelay": "", "restartLimit": float64(0), "restartResetAfter": "1m",
		"stopMethod": "auto", "stopTimeout": "10s",
		"lastRun": nil, "lastResult": nil, "lastResultMessage": nil,
		"supervisor": "D:\\Tools\\backrun.exe", "taskPath": "\\Backrun\\服务 A",
		"runtime": nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("info returned %+v, want %+v", got, want)
	}
	out.Reset()
	if err := info(&out, task, false); err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{"启动参数    （无）", "环境变量    继承，无自定义规则", "上次运行    未知", "上次结果    未知",
		"日志时间戳  off", "日志轮转    off", "轮转大小    50MiB", "轮转周期    off", "保留份数    不限",
		"重启延迟    5s", "最大延迟    未设置（固定延迟）", "重启上限    不限", "稳定时长    1m", "停止方式    auto", "停止超时    10s"} {
		if !strings.Contains(out.String(), row) {
			t.Errorf("missing %q in %q", row, out.String())
		}
	}
}

func TestInfoSavedEnvironment(t *testing.T) {
	task := scheduler.Task{Config: config.Config{Executable: `C:\worker.exe`, Environment: []config.EnvVar{
		{Name: "MODE", Value: "中文 x=y"},
		{Name: "Path", Value: `D:\bin;%Path%`, Expand: true},
		{Name: "EMPTY"},
		{Name: "HIDDEN", Unset: true},
		{Name: "MULTI", Value: "a\r\nb\tc"},
	}}}
	var out bytes.Buffer
	if err := info(&out, task, false); err != nil {
		t.Fatal(err)
	}
	const rows = `环境变量    set MODE=中文 x=y
            expand Path=D:\bin;%Path%
            set EMPTY=
            unset HIDDEN
            set MULTI="a\r\nb\tc"
`
	if !strings.Contains(out.String(), rows) {
		t.Errorf("unexpected environment: %q", out.String())
	}
	out.Reset()
	if err := info(&out, task, true); err != nil {
		t.Fatal(err)
	}
	var got struct{ Environment []map[string]any }
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"name": "MODE", "action": "set", "value": "中文 x=y"},
		{"name": "Path", "action": "expand", "value": `D:\bin;%Path%`},
		{"name": "EMPTY", "action": "set", "value": ""},
		{"name": "HIDDEN", "action": "unset", "value": nil},
		{"name": "MULTI", "action": "set", "value": "a\r\nb\tc"},
	}
	if !reflect.DeepEqual(got.Environment, want) {
		t.Fatalf("unexpected environment: %#v", got.Environment)
	}
}

func TestInfoSavedSettings(t *testing.T) {
	code := uint32(0xE0000068)
	args := []string{"a\"b", "", "a b", "c d\\", "a\tb", "路径", "--help", "--"}
	task := scheduler.Task{
		Name: "worker", State: "Running", Command: "D:\\tools\\old.exe",
		LastRun: "2026-12-25 09:30:00", LastResult: &code,
		Config: config.Config{
			Description: "第一行\n第二行", Autostart: true, AutostartDelay: 30 * time.Second, Executable: "D:\\worker.exe", Arguments: slices.Clone(args),
			WorkingDirectory: "D:\\work dir", Stdin: "D:\\in", Stdout: "D:\\out", Stderr: "D:\\err",
			LogTimestamp: "both", LogRotate: "online", LogRotateSize: "100MiB", LogRotateInterval: "daily", LogRotateKeep: "10",
			Restart: "on-failure", RestartDelay: "5000ms", RestartMaxDelay: "60s", RestartLimit: "5", RestartResetAfter: "2m",
			StopMethod: "force", StopTimeout: "12000ms",
		},
	}
	var out bytes.Buffer
	if err := info(&out, task, false); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, s := range []string{"\"第一行\\n第二行\"", "D:\\tools\\old.exe", "on-failure", "5000ms",
		"登录自启    开启，延迟 30 秒", "最大延迟    60s", "重启上限    5 次", "稳定时长    2m",
		"日志时间戳  both", "日志轮转    online", "轮转大小    100MiB", "轮转周期    daily", "保留份数    10",
		"停止方式    force", "停止超时    12000ms（直接终止时不使用）"} {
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
	if got.Description != task.Config.Description || !got.Autostart || got.AutostartDelay != "30s" || !slices.Equal(got.Arguments, args) ||
		got.WorkingDirectory != task.Config.WorkingDirectory || got.Stdin != task.Config.Stdin ||
		got.Stdout != task.Config.Stdout || got.Stderr != task.Config.Stderr || got.Restart != "on-failure" ||
		got.LogTimestamp != "both" || got.LogRotate != "online" || got.LogRotateSize != "100MiB" ||
		got.LogRotateInterval != "daily" || got.LogRotateKeep != 10 ||
		got.RestartMaxDelay != "60s" || got.RestartLimit != 5 || got.RestartResetAfter != "2m" ||
		got.StopMethod != "force" || got.StopTimeout != "12000ms" ||
		got.RestartDelay != "5000ms" || got.LastRun == nil || *got.LastRun != "2026-12-25T09:30:00" ||
		got.LastResult == nil || *got.LastResult != code {
		t.Fatalf("unexpected info: %s", out.String())
	}
	if got.LastResultMessage == nil || *got.LastResultMessage == "" || !strings.Contains(text, "上次结果    "+*got.LastResultMessage+"(0xE0000068)\n") {
		t.Fatalf("missing Backrun failure description in info: %q, %s", text, out.String())
	}
}

func TestStatusSchedulerResult(t *testing.T) {
	code := uint32(windows.SCHED_S_TASK_TERMINATED)
	task := scheduler.Task{State: "Ready", LastResult: &code}
	var out bytes.Buffer
	if err := status(&out, task, true); err != nil {
		t.Fatal(err)
	}
	var got taskStatus
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.LastResult == nil || *got.LastResult != code || got.LastResultMessage == nil || *got.LastResultMessage == "" {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := status(&out, task, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "上次结果\t"+*got.LastResultMessage+"(0x41306)\n") {
		t.Fatal(out.String())
	}
}

func TestStatusWithoutSnapshot(t *testing.T) {
	code := uint32(23)
	task := scheduler.Task{
		Name: fmt.Sprintf("%s-%d", t.Name(), os.Getpid()), State: "Running",
		LastRun: "2026-12-25 09:30:00", LastResult: &code,
		Config: config.Config{AutostartDelay: 90 * time.Second, Arguments: []string{"private"}, Environment: []config.EnvVar{{Name: "MODE", Value: "private-env"}}},
	}
	var out bytes.Buffer
	if err := status(&out, task, true); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name": task.Name, "state": "Running", "autostart": false, "autostartDelay": "1m30s",
		"lastRun": "2026-12-25T09:30:00", "lastResult": float64(23), "lastResultMessage": nil, "runtime": nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("status returned %+v, want %+v", got, want)
	}
	for _, state := range []string{"Running", "Ready"} {
		task.State = state
		out.Reset()
		if err := status(&out, task, false); err != nil {
			t.Fatal(err)
		}
		text := out.String()
		if strings.Contains(text, "private") || !strings.Contains(text, "上次结果\t0x17\n") ||
			!strings.Contains(text, "登录自启\t关闭，保留延迟 1 分钟 30 秒") ||
			strings.Contains(text, "配置状态\t未知") != task.Active() ||
			strings.Contains(text, "运行实例\t未知") != task.Active() {
			t.Error(text)
		}
	}
}

func TestInfoAndStatusRuntime(t *testing.T) {
	task := scheduler.Task{Name: fmt.Sprintf("%s-%d", t.Name(), os.Getpid()), State: "Running"}
	task.Config.RestartLimit = "5"
	task.Config.StopMethod, task.Config.StopTimeout = "wm-close", "3500ms"
	p := instance.Publish(task.Name, task.Config)
	if p == nil {
		t.Fatal("could not publish test instance")
	}
	defer p.Close()
	p.Started(1234, time.Now(), 0)
	task.Config.Arguments = []string{"private-argument"}
	task.Config.Environment = []config.EnvVar{{Name: "PRIVATE_ENV", Value: "private-value"}}
	for _, phase := range []string{instance.Running, instance.Handoff, instance.Waiting} {
		switch phase {
		case instance.Handoff:
			p.HandedOff()
		case instance.Waiting:
			p.WaitingUntil(time.Now(), 5*time.Second, 0)
		}
		for _, print := range []func(io.Writer, scheduler.Task, bool) error{status, info} {
			var out bytes.Buffer
			if err := print(&out, task, true); err != nil {
				t.Fatal(err)
			}
			var got taskStatus
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			d := got.Runtime
			if d == nil || d.VersionState != instance.VersionSame || got.State != "Running" || d.Phase != phase || d.SupervisorPID != uint32(os.Getpid()) ||
				d.ConfigState != instance.ConfigPending || !slices.Equal(d.ChangedKeys, []string{"arguments", "env"}) ||
				d.StopMethod != "wm-close" || d.StopTimeout != "3.5s" ||
				d.ConsecutiveText() != "0 / 5 次" || (d.RestartDelay == "5s") != (phase == instance.Waiting) ||
				(d.ProcessPID != nil) != (phase == instance.Running) || (d.NextRestartAt != nil) != (phase == instance.Waiting) {
				t.Fatalf("%s: %s", phase, out.String())
			}
			out.Reset()
			if err := print(&out, task, false); err != nil {
				t.Fatal(err)
			}
			text := out.String()
			if !strings.Contains(text, d.PhaseText()) || !strings.Contains(text, d.BuildText()) ||
				!strings.Contains(text, "wm-close，总超时 3.5s") ||
				!strings.Contains(text, "连续重启") || !strings.Contains(text, "0 / 5 次") ||
				strings.Contains(text, "本次延迟") != (phase == instance.Waiting) ||
				!strings.Contains(text, "待重启（启动参数、环境变量）") ||
				strings.Contains(text, "目标进程") != (phase == instance.Running) ||
				strings.Contains(text, "上轮时长") != (phase == instance.Waiting) ||
				strings.Contains(text, "下次重启") != (phase == instance.Waiting) {
				t.Errorf("%s: %s", phase, text)
			}
		}
	}
}

func TestRuntimeTextStopping(t *testing.T) {
	d := &instance.Details{Runtime: instance.Runtime{Phase: instance.Stopping, StopMethod: "force", StopTimeout: "20s"}}
	text := runtimeText(scheduler.Task{State: "Running"}, d, "\t")
	if !strings.Contains(text, "正在停止") || !strings.Contains(text, "实例停止策略\tforce") || strings.Contains(text, "总超时") {
		t.Fatal(text)
	}
}

func TestRuntimeTextLegacyRestart(t *testing.T) {
	next := time.Now().Add(time.Minute)
	d := &instance.Details{Runtime: instance.Runtime{Phase: instance.Waiting, RestartCount: 7, NextRestartAt: &next}}
	text := runtimeText(scheduler.Task{}, d, "\t")
	if !strings.Contains(text, "自动重启\t7 次") || !strings.Contains(text, "下次重启") ||
		strings.Contains(text, "连续重启") || strings.Contains(text, "本次延迟") {
		t.Fatal(text)
	}
}

func TestInfoAndStatusWriteError(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	r.Close()
	for _, asJSON := range []bool{false, true} {
		if err := info(w, scheduler.Task{}, asJSON); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("info JSON=%t: closed pipe returned %v", asJSON, err)
		}
		if err := status(w, scheduler.Task{}, asJSON); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("status JSON=%t: closed pipe returned %v", asJSON, err)
		}
	}
}
