package eventlog

import (
	"fmt"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestDecode(t *testing.T) {
	const raw = `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event">
<System><Provider Name="Backrun"/><EventID Qualifiers="0">104</EventID><Level>2</Level>
<TimeCreated SystemTime="2026-12-27T09:56:00.5673886Z"/></System>
<EventData><Data>[工作] O'Brien &amp; 测试] 打开 stdout 失败，Win32 32</Data></EventData></Event>`
	got, err := decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := Entry{
		Time: time.Date(2026, 12, 27, 9, 56, 0, 567388600, time.UTC).Local(),
		ID:   Stream, Level: "error", Scope: "task", Name: "工作] O'Brien & 测试", Message: "打开 stdout 失败，Win32 32",
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestLevels(t *testing.T) {
	for _, tc := range []struct {
		ids       []uint32
		kind      uint16
		level     int
		key, text string
	}{
		{[]uint32{Config, Process, Job, Stream, RestartLimit, LogWrite, CLIFailed, GUIFailed}, windows.EVENTLOG_ERROR_TYPE, 2, "error", "错误"},
		{[]uint32{Exit, Restart, StopFallback, LogRotate, LogCleanup}, windows.EVENTLOG_WARNING_TYPE, 3, "warning", "警告"},
		{[]uint32{Started, Completed, Stopped, GracefulStop, ForcedStop}, windows.EVENTLOG_INFORMATION_TYPE, 4, "info", "信息"},
		{[]uint32{ProgramStarted, ProgramExited, TaskCreated, TaskUpdated, TaskDeleted}, windows.EVENTLOG_INFORMATION_TYPE, 4, "info", "信息"},
	} {
		for _, id := range tc.ids {
			if got := eventType(id); got != tc.kind {
				t.Errorf("event %d has type %d, want %d", id, got, tc.kind)
			}
		}
		data := fmt.Sprintf("<Event><System><Level>%d</Level></System></Event>", tc.level)
		e, err := decode([]byte(data))
		if err != nil || e.Level != tc.key || e.LevelText() != tc.text {
			t.Errorf("level %d: %+v, %v", tc.level, e, err)
		}
	}
}

func TestUnexpectedEvent(t *testing.T) {
	const raw = `<Event><EventData><Data>无任务前缀</Data></EventData></Event>`
	e, err := decode([]byte(raw))
	if err != nil || e.Name != "" || e.Message != "无任务前缀" || e.Level != "unknown" || e.LevelText() != "未知" {
		t.Fatal(e, err)
	}
	if _, err := decode([]byte("<Event>")); err == nil {
		t.Error("accepted truncated XML")
	}
	if _, err := Read(Query{Limit: -1}); err == nil {
		t.Error("accepted a negative limit")
	}
}

func TestQueryScope(t *testing.T) {
	const raw = `<Event><System><EventID>%d</EventID></System><EventData><Data>[System] 事件</Data></EventData></Event>`
	task, err := decode([]byte(fmt.Sprintf(raw, Started)))
	if err != nil || task.Name != "System" || task.Scope != "task" {
		t.Fatal(task, err)
	}
	program, err := decode([]byte(fmt.Sprintf(raw, ProgramStarted)))
	if err != nil || program.Name != "" || program.Scope != "system" || program.Message != "[System] 事件" {
		t.Fatal(program, err)
	}
	for _, tc := range []struct {
		q             Query
		task, program bool
	}{
		{Query{}, true, true},
		{Query{Name: "system"}, true, false},
		{Query{Name: "sys"}, false, false},
		{Query{System: true}, false, true},
	} {
		if tc.q.matches(task) != tc.task || tc.q.matches(program) != tc.program {
			t.Errorf("wrong matches for %+v", tc.q)
		}
	}
	if _, err := Read(Query{System: true, Name: "system"}); err == nil {
		t.Fatal("accepted conflicting filters")
	}
}

type comFailure struct{}

func (comFailure) Error() string   { return "sensitive details" }
func (comFailure) HRESULT() uint32 { return 0x80070005 }

func TestGUIFailure(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("secret: %w", comFailure{}), "GUI 读取任务列表失败，HRESULT 0x80070005"},
		{fmt.Errorf("secret: %w", windows.ERROR_FILE_NOT_FOUND), "GUI 读取任务列表失败，Win32 2"},
		{fmt.Errorf("secret"), "GUI 读取任务列表失败"},
	} {
		if got := GUIFailure("read-tasks", tc.err).Text(GUIFailed); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
