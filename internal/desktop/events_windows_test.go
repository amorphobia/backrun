package desktop

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/egoist/mygo/ui"
)

func TestEventPanel(t *testing.T) {
	for _, modern := range []bool{true, false} {
		m := newManager()
		tasks := exampleTasks()
		m.setTasks(tasks, "")
		var queries []eventlog.Query
		var finish func([]eventlog.Entry, error)
		m.events.read = func(query eventlog.Query, done func([]eventlog.Entry, error)) {
			queries = append(queries, query)
			finish = done
		}
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 704, 380)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("click %q (modern %t): %v; %v", label, modern, err, tt.Texts())
			}
		}
		check := func(count int, want eventlog.Query) {
			t.Helper()
			if len(queries) != count || queries[count-1] != want {
				t.Fatal(queries, tt.Texts())
			}
		}
		first := eventlog.Query{Name: tasks[0].Name, Limit: 50}
		second := eventlog.Query{Name: tasks[1].Name, Limit: 50}
		all := eventlog.Query{Limit: 50}
		system := eventlog.Query{System: true, Limit: 50}
		if len(queries) != 0 {
			t.Fatal("read events before opening tab")
		}
		click("事件记录")
		check(1, first)
		if !tt.HasText("正在读取事件…") {
			t.Fatal(tt.Texts())
		}
		click(tasks[1].Name)
		check(1, first)
		finish([]eventlog.Entry{{Message: "旧查询结果"}}, nil)
		tt.Frame()
		check(2, second)
		if tt.HasText("旧查询结果") {
			t.Fatal(tt.Texts())
		}
		finish(nil, nil)
		tt.Frame()
		m.setTasks(tasks, "")
		tt.Frame()
		check(2, second)
		if !tt.HasText("暂无事件记录") {
			t.Fatal(tt.Texts())
		}
		click("全部事件")
		check(3, all)
		when := time.Date(2026, 12, 27, 17, 53, 35, 0, time.Local)
		program := eventlog.Entry{Time: when.Add(-time.Minute), Scope: "system", Level: "error", Message: "查询任务列表失败"}
		finish([]eventlog.Entry{
			{Time: when, ID: 104, Scope: "task", Level: "error", Name: "已删除任务", Message: "打开标准输出失败"},
			program,
		}, nil)
		tt.Frame()
		for _, label := range []string{"2026-12-27 17:53:35", "错误", "ID 104", "任务 · 已删除任务", "打开标准输出失败", "程序 · Backrun", program.Message} {
			if !tt.HasText(label) {
				t.Fatal(label, tt.Texts())
			}
		}
		if texts := tt.Texts(); slices.Index(texts, "打开标准输出失败") >= slices.Index(texts, program.Message) {
			t.Fatal("event order", texts)
		}
		click("程序事件")
		check(4, system)
		finish([]eventlog.Entry{program}, nil)
		tt.Frame()
		if !tt.HasText(program.Message) || tt.HasText("打开标准输出失败") {
			t.Fatal(tt.Texts())
		}
		click("刷新事件")
		check(5, system)
		finish(nil, errors.New("访问被拒绝"))
		tt.SetDark(true)
		tt.Frame()
		if !tt.HasText("无法读取事件记录") || !tt.HasText("访问被拒绝") || tt.HasText(program.Message) {
			t.Fatal(tt.Texts())
		}
		click("概览")
		click("事件记录")
		check(6, second)
		finish(nil, nil)
		// F5 must refresh events even if scheduler enumeration is in progress.
		m.refreshing = true
		m.dispatch = m.perform
		tt.Key(0, ui.KeyF5)
		tt.Frame()
		check(7, second)
		click("程序事件")
		check(7, second)
		finish([]eventlog.Entry{{Scope: "task", Message: "旧任务事件"}}, nil)
		tt.Frame()
		check(8, system)
		if tt.HasText("旧任务事件") {
			t.Fatal(tt.Texts())
		}
		finish([]eventlog.Entry{program}, nil)
		tt.Frame()
		click("当前任务")
		check(9, second)
	}
}

func TestHistoryWithoutTasks(t *testing.T) {
	for _, modern := range []bool{true, false} {
		m := newManager()
		var reads int
		m.events.read = func(query eventlog.Query, done func([]eventlog.Entry, error)) {
			reads++
			if query.Name != "" || query.Limit != 50 {
				t.Fatalf("unexpected filter %+v", query)
			}
			if query.System {
				done([]eventlog.Entry{{Scope: "system", Message: "查询任务列表失败"}}, nil)
			} else {
				done([]eventlog.Entry{{Scope: "task", Name: "已删除任务", Message: "任务已停止"}}, nil)
			}
		}
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 704, 380)
		open := func() {
			t.Helper()
			if err := tt.Click("查看事件记录"); err != nil {
				t.Fatal(err, tt.Texts())
			}
			if tt.HasText("当前任务") || !tt.HasText("全部事件") || !tt.HasText("任务 · 已删除任务") || !tt.HasText("任务已停止") {
				t.Fatal(tt.Texts())
			}
		}
		open()
		if err := tt.Click("程序事件"); err != nil || !tt.HasText("查询任务列表失败") || tt.HasText("任务已停止") {
			t.Fatal(err, tt.Texts())
		}
		if err := tt.Click("返回"); err != nil || !tt.HasText("还没有任务") {
			t.Fatal(err, tt.Texts())
		}
		m.loadErr = errors.New("调度器连接失败")
		tt.Frame()
		open()
		m.loadErr = nil
		m.setTasks(exampleTasks(), "")
		tt.Frame()
		if m.showHistory || !tt.HasText("概览") || tt.HasText("任务 · 已删除任务") || reads != 3 {
			t.Fatal(reads, tt.Texts())
		}
	}
}
