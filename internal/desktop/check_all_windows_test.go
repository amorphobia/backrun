package desktop

import (
	"errors"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo/ui"
)

func TestCheckAllToolbar(t *testing.T) {
	for _, modern := range []bool{true, false} {
		m := newManager()
		var action string
		m.dispatch = func(a string, _ scheduler.Task) { action = a }
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 704, 380)
		buttonBounds := func(label string) ui.Rect {
			t.Helper()
			button, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok {
				t.Fatalf("toolbar button %q not found", label)
			}
			box := button.Bounds
			if box.W <= 0 || box.H <= 0 || box.X < 12 || box.X+box.W > 12+225 {
				t.Fatalf("button %q outside the original toolbar: %+v", label, box)
			}
			return box
		}
		// Font fallback can change the height of labels and their buttons.
		// Require a horizontal gap and substantial overlap on the vertical axis.
		sameRow := func(left, right ui.Rect) bool {
			overlap := min(left.Y+left.H, right.Y+right.H) - max(left.Y, right.Y)
			return left.X+left.W < right.X && overlap >= 0.75*min(left.H, right.H)
		}
		var prev ui.Rect
		for i, label := range []string{"新建", "导入…", "检查全部…", "刷新"} {
			box := buttonBounds(label)
			if i > 0 && !sameRow(prev, box) {
				t.Fatalf("button %q wrapped or overlapped its neighbor: %+v, %+v", label, prev, box)
			}
			prev = box
			if err := tt.Click(label); err != nil || action != []string{"add", "import", "check-all", "refresh"}[i] {
				t.Fatalf("button %q dispatched %q: %v", label, action, err)
			}
		}
		tt.SetPreferences(ui.Preferences{TextScale: 1.25})
		check, refresh := buttonBounds("检查全部…"), buttonBounds("刷新")
		if !sameRow(check, refresh) {
			t.Fatalf("scaling split or overlapped the check and refresh buttons: %+v, %+v", check, refresh)
		}
		m.busy, action = "正在处理…", ""
		tt.Frame()
		_ = tt.Click("检查全部…")
		if action != "" {
			t.Fatal("busy toolbar accepted a check")
		}
	}
}

func TestCheckAllDialog(t *testing.T) {
	for _, modern := range []bool{true, false} {
		d := checkDialog{loading: true, selected: -1}
		var action string
		tt := ui.NewTester(func(c *ui.Context) {
			applyTheme(c, modern)
			if a := d.content(c); a != "" {
				action = a
			}
		}, 534, 248)
		if !tt.HasText("正在检查全部任务") {
			t.Fatal(tt.Texts())
		}
		tt.Key(0, ui.KeyF5)
		_ = tt.Click("查看任务")
		if action != "" {
			t.Fatal("submitted while loading", action)
		}
		d.loading, d.err = false, errors.New("未能连接调度器")
		tt.Frame()
		if !tt.HasText("未能连接调度器") {
			t.Fatal(tt.Texts())
		}
		tt.Key(0, ui.KeyF5)
		if action != "refresh" {
			t.Fatal(action)
		}
		action, d.err = "", nil
		d.report = core.AllReport{Skipped: 1}
		d.filter()
		tt.Frame()
		if !tt.HasText("没有可检查的任务") || !tt.HasText("跳过 1 项") {
			t.Fatal(tt.Texts())
		}
		d.report.Tasks = []core.TaskCheck{
			{Name: "日志归档", Level: "ok"},
			{Name: "资料同步", Level: "notice", Checks: []core.CheckResult{{Key: "config", Level: "notice", Message: "待重启（环境变量）"}}},
			{Name: "文件服务", Level: "error", Checks: []core.CheckResult{{Key: "executable", Level: "error", Message: "不存在", Path: "private-path"}}},
		}
		d.report.Notices, d.report.Errors = 1, 1
		d.filter()
		tt.Frame()
		if !tt.HasText("日志归档") || !tt.HasText("待重启（环境变量）") || !tt.HasText("不存在") || tt.HasText("private-path") {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("文件服务"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("仅显示异常和提示"); err != nil || tt.HasText("日志归档") || !tt.HasText("资料同步") || d.selected != 1 {
			t.Fatalf("filter lost selection %d: %v, %v", d.selected, err, tt.Texts())
		}
		if err := tt.Click("资料同步"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyEnter)
		if action != "open" || d.rows[d.selected].Name != "资料同步" {
			t.Fatal(action, d.selected)
		}
		action = ""
		d.report = core.AllReport{Tasks: []core.TaskCheck{{Name: "日志归档", Level: "ok"}}}
		d.filter()
		tt.Frame()
		if !tt.HasText("没有异常或提示") || d.selected != -1 {
			t.Fatal(tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		if action != "close" {
			t.Fatal(action)
		}
	}
}

func TestOpenCheckResult(t *testing.T) {
	tasks := exampleTasks()
	src := tasks[0]
	row := core.TaskCheck{Name: src.Name, State: src.State, Level: "notice", Checks: []core.CheckResult{
		{Key: "definition", Level: "ok", Message: "配置有效"},
		{Key: "config", Level: "notice", Message: "待重启（环境变量）"},
	}}
	m := newManager()
	m.instances = map[string]*instance.Details{src.Name: {ConfigState: instance.ConfigApplied, VersionState: instance.VersionSame}}
	m.showArgs, m.showEnv = true, true
	m.setTasks(tasks, src.Name)
	m.showCheck(src, row)
	if m.page != detailCheck || len(m.checks) != 1 || m.checks[0].Key != "definition" || m.showArgs || m.showEnv {
		t.Fatal("stale runtime notice or stale preview", m.checks)
	}
	m.instances[src.Name].VersionState = instance.VersionDifferent
	m.setTasks(tasks, "")
	if len(m.checks) != 2 || m.checks[1].Key != "version" {
		t.Fatal("runtime comparison not updated", m.checks)
	}
	tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, true); m.content(c) }, 920, 548)
	if !tt.HasText("监管器版本与当前 Backrun 不同") || !tt.HasText("提示") || tt.HasText("private-setting") {
		t.Fatal(tt.Texts())
	}
	tasks[0].Config.Description = "已修改"
	m.setTasks(tasks, src.Name)
	m.showCheck(src, row)
	if m.checks != nil || !strings.Contains(m.message, "已变化") {
		t.Fatal("showed an outdated check", m.checks)
	}
	m.setTasks(tasks[1:], src.Name)
	m.showCheck(src, row)
	if m.checks != nil || m.page == detailCheck || !strings.Contains(m.message, "已不存在") {
		t.Fatal("opened another task's result", m.message)
	}
}
