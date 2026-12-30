package eventlog

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/resultcode"
	"golang.org/x/sys/windows"
)

func readInsertions(t *testing.T, id uint32, data ...string) Entry {
	t.Helper()
	var raw bytes.Buffer
	fmt.Fprintf(&raw, "<Event><System><EventID>%d</EventID><Level>4</Level></System><EventData>", id)
	for _, s := range data {
		raw.WriteString("<Data>")
		if err := xml.EscapeText(&raw, []byte(s)); err != nil {
			t.Fatal(err)
		}
		raw.WriteString("</Data>")
	}
	raw.WriteString("</EventData></Event>")
	e, err := decode(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestLocalizeEventsOnRead(t *testing.T) {
	const name = "工作] A & B"
	err := fmt.Errorf("secret: %w", windows.ERROR_SHARING_VIOLATION)
	defer i18n.Set("zh-CN")
	for _, tc := range []struct {
		id     uint32
		m      Message
		en, zh string
	}{
		{Config, Failure("environment", fmt.Errorf("secret")), "environment failed (Backrun 0xE0000065)", "准备目标进程环境 失败，Backrun 0xE0000065"},
		{Process, Failure("CreateProcessW", err), "CreateProcessW failed (Win32 32)", "CreateProcessW 失败，Win32 32"},
		{Job, Failure("wait-job", comFailure{}), "termination failed (HRESULT 0x80070005)", "确认进程树退出 失败，HRESULT 0x80070005"},
		{LogWrite, Failure("stdout", err), "Writing the stdout log failed (Win32 32)", "写入 stdout 日志失败，Win32 32"},
		{LogRotate, Failure("stderr", err), "Rotating the stderr log failed (Win32 32)", "轮转 stderr 日志失败，Win32 32"},
		{LogCleanup, Failure("stdout", err), "Managing stdout log archives failed (Win32 32)", "管理 stdout 日志归档失败，Win32 32"},
		{Stream, Failure("stdout", err), "Opening stdout failed (Win32 32)", "打开 stdout 失败，Win32 32"},
		{Exit, ExitCode(23), "exited with code 23", "退出码 23"},
		{Restart, Retry(0, 0, 10*time.Millisecond), "Restarting in 10ms", "已连续重启 0 次，计划在 10ms 后重启"},
		{RestartLimit, Retry(23, 3, 0), "limit of 3 consecutive restarts", "上限 3 次，停止重试，首进程退出码 23"},
		{Started, Message{}, "Target process started", "目标进程已启动"},
		{Completed, Message{}, "exit code 0", "退出码 0"},
		{Stopped, Message{}, "Task stopped", "停止任务"},
		{GracefulStop, Signaled("both", 0), "after Ctrl+C and WM_CLOSE", "发送 Ctrl+C、WM_CLOSE"},
		{GracefulStop, Signaled("ctrl-c", 0), "after Ctrl+C", "发送 Ctrl+C"},
		{ForcedStop, Message{}, "Force-stopped", "按请求强制"},
		{ForcedStop, ThroughScheduler(), "Task Scheduler", "任务计划程序"},
		{StopFallback, ThroughScheduler(), "Supervisor unavailable", "监管器不可用"},
		{StopFallback, Signaled("wm-close", time.Second), "Sent WM_CLOSE and waited 1s", "发送 WM_CLOSE 后等待 1s"},
		{StopFallback, Unavailable("auto"), "stop request (auto)", "停止请求（auto）"},
		{TaskCreated, Registration(name), "Created task “" + name, "已创建任务“" + name},
		{TaskUpdated, Registration(name), "Updated task “" + name, "已修改任务“" + name},
		{TaskDeleted, Registration(name), "Deleted task “" + name, "已删除任务“" + name},
		{ProgramStarted, Program("GUI", 0, nil), ") started", "）已启动"},
		{ProgramExited, Program("CLI list", 1, nil), "exited with code 1", "已退出，退出码 1"},
		{CLIFailed, ParseFailure(), "parse command-line", "命令行参数解析失败"},
		{CLIFailed, Program("CLI import", 1, err), "failed (Win32 32)", "执行失败，Win32 32"},
		{GUIFailed, Program("GUI", 1, err), "failed (Win32 32)", "执行失败，Win32 32"},
		{GUIFailed, GUIFailure("force-stop", err), "force-stop the task (Win32 32)", "GUI 强制停止任务失败，Win32 32"},
		{GUIFailed, GUIFailure("repair", err), "repair the supervisor path (Win32 32)", "GUI 修复监管程序路径失败，Win32 32"},
		{GUIFailed, GUIFailure("rebind", err), "rebind the supervisor (Win32 32)", "GUI 重新绑定监管程序失败，Win32 32"},
	} {
		i18n.Set("zh-CN")
		scope, wantName := "system", ""
		if tc.id < 400 {
			scope, wantName = "task", name
			tc.m.Name = name
		}
		en, params, err := tc.m.insertions(tc.id)
		if err != nil || strings.Contains(en+params, "secret") || strings.Contains(en+params, "sensitive") ||
			!strings.Contains(en, tc.en) || (scope == "task" && !strings.HasPrefix(en, "["+name+"] ")) {
			t.Errorf("%d invalid insertions %q %q, %v", tc.id, en, params, err)
			continue
		}
		zh := readInsertions(t, tc.id, en, params)
		if zh.Scope != scope || zh.Name != wantName || !strings.Contains(zh.Message, tc.zh) || zh.LevelText() != "信息" {
			t.Errorf("%d zh-CN: %+v", tc.id, zh)
		}
		i18n.Set("en-US")
		us := readInsertions(t, tc.id, en, params)
		if us.Scope != scope || us.Name != wantName || !strings.Contains(us.Message, tc.en) || us.LevelText() != "Information" || tc.m.Text(tc.id) != en {
			t.Errorf("%d en-US: %+v", tc.id, us)
		}
		if again, same, _ := tc.m.insertions(tc.id); again != en || same != params {
			t.Errorf("%d writer locale changed insertions", tc.id)
		}
	}
}

func TestSystemErrorDetailOnRead(t *testing.T) {
	defer i18n.Set("zh-CN")
	for _, tc := range []struct {
		id   uint32
		m    Message
		code uint32 // zero when no system message should be added
	}{
		{Stream, Failure("stdout", windows.ERROR_SHARING_VIOLATION), 32},
		{GUIFailed, GUIFailure("read-tasks", comFailure{}), 0x80070005},
		{CLIFailed, Program("CLI import", 1, windows.ERROR_FILE_NOT_FOUND), 2},
		{Process, Failure("CreateProcessW", windows.Errno(0xE0ABCDEF)), 0},
		{Config, Failure("environment", nil), 0},
		{Exit, ExitCode(2), 0},
		{Restart, Retry(32, 1, time.Second), 0},
	} {
		if tc.id < 400 {
			tc.m.Name = "demo"
		}
		raw, data, err := tc.m.insertions(tc.id)
		if err != nil {
			t.Fatal(err)
		}
		for _, locale := range []string{"en-US", "zh-CN"} {
			i18n.Set(locale)
			want := strings.TrimPrefix(tc.m.Text(tc.id), "[demo] ")
			if tc.code != 0 {
				detail := resultcode.Windows(tc.code)
				if detail == "" {
					t.Fatalf("no system description for %#x (%s)", tc.code, locale)
				}
				want += " " + detail
			}
			if got := readInsertions(t, tc.id, raw, data); got.Message != want {
				t.Errorf("event %d (%s): got %q, want %q", tc.id, locale, got.Message, want)
			}
		}
	}
}

func TestFallbackToOriginalInsertion(t *testing.T) {
	const original = "[测试] First insertion"
	const data = `{"v":1,"name":"测试","key":"exit","args":{"code":22}}`
	for _, bad := range []string{
		"", data[:len(data)-1], data + " trailing", data + "{}",
		strings.Replace(data, `"v":1`, `"v":2`, 1),
		strings.Replace(data, "测试", "another task", 1),
		strings.Replace(data, "exit", "unknown", 1),
		strings.Replace(data, "exit", "started", 1),
		strings.Replace(data, "22", "-1", 1),
		strings.Replace(data, "22", "4294967296", 1),
		strings.Replace(data, "22", "null", 1),
		strings.Replace(data, "22", `"secret"`, 1),
		strings.Replace(data, "22", `22,"extra":1`, 1),
		strings.Replace(data, "22", `22,"stage":"stdout"`, 1),
		strings.Replace(data, "22", `22,"win32":2`, 1),
	} {
		if got := readInsertions(t, Exit, original, bad); got.Name != "测试" || got.Message != "First insertion" {
			t.Errorf("accepted %q: %+v", bad, got)
		}
	}
	if got := readInsertions(t, Exit, original+" ] text", data); got.Name != "测试" || !strings.Contains(got.Message, "退出码 22") {
		t.Fatal(got)
	}
	i18n.Set("en-US")
	defer i18n.Set("zh-CN")
	if got := readInsertions(t, Started, "[测试] 旧版事件"); got.Message != "旧版事件" || got.Name != "测试" {
		t.Fatal(got)
	}
}

func TestRejectUntrustedEventFields(t *testing.T) {
	for _, tc := range []struct {
		id uint32
		m  Message
	}{
		{GUIFailed, GUIFailure("secret", nil)},
		{ProgramStarted, Program("CLI import secret", 0, nil)},
		{LogWrite, Failure("secret", windows.ERROR_ACCESS_DENIED)},
		{Stream, Failure("secret", windows.ERROR_ACCESS_DENIED)},
		{Stream, Failure("CreateProcessW", windows.ERROR_ACCESS_DENIED)},
		{StopFallback, Unavailable("secret")},
		{GracefulStop, Signaled("secret", 0)},
		{999, Message{}},
	} {
		if tc.id < 400 {
			tc.m.Name = "test"
		}
		if text, params, err := tc.m.insertions(tc.id); err == nil || text != "" || params != "" {
			t.Fatalf("event %d: %q %q, %v", tc.id, text, params, err)
		}
	}
}
