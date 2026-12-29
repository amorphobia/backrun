package desktop

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo/ui"
)

func TestCheckAllToolbar(t *testing.T) {
	defer i18n.Set("zh-CN")
	for _, labels := range []struct {
		locale, add, more, newTask, importXML, check, refresh string
	}{
		{"zh-CN", "新建", "更多新建方式", "新建任务…", "导入 XML…", "检查全部", "刷新"},
		{"en-US", "New", "More ways to create a task", "New task…", "Import XML…", "Check all", "Refresh"},
	} {
		i18n.Set(labels.locale)
		for _, modern := range []bool{true, false} {
			m := newManager()
			var actions []string
			m.dispatch = func(a string, _ scheduler.Task) { actions = append(actions, a) }
			tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 704, 380)
			buttonBounds := func(role ui.Role, label string) ui.Rect {
				t.Helper()
				button, ok := tt.AccessByRole(role, label)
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
			// Require substantial overlap on the vertical axis.
			sameRow := func(left, right ui.Rect) bool {
				overlap := min(left.Y+left.H, right.Y+right.H) - max(left.Y, right.Y)
				return left.X+left.W <= right.X && overlap >= 0.75*min(left.H, right.H)
			}
			for _, scale := range []float32{1, 1.25} {
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				add, more := buttonBounds(ui.RoleButton, labels.add), buttonBounds(ui.RoleMenuButton, labels.more)
				check, refresh := buttonBounds(ui.RoleButton, labels.check), buttonBounds(ui.RoleButton, labels.refresh)
				wrapped := scale > 1 && min(check.Y, refresh.Y) >= max(add.Y+add.H, more.Y+more.H)
				if !sameRow(add, more) || add.X+add.W != more.X || !sameRow(check, refresh) ||
					!wrapped && !sameRow(more, check) {
					t.Fatalf("toolbar layout (%s, modern=%t, scale=%v): %+v %+v %+v %+v", labels.locale, modern, scale, add, more, check, refresh)
				}
			}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			click(labels.add)
			for _, item := range []string{labels.newTask, labels.importXML} {
				click(labels.more)
				if err := tt.ChooseMenuItem(item); err != nil {
					t.Fatal(err, tt.Menu())
				}
			}
			tt.Key(ui.Ctrl, ui.KeyN)
			click(labels.check)
			click(labels.refresh)
			tt.Key(0, ui.KeyF5)
			want := []string{"add", "add", "import", "add", "check-all", "refresh", "refresh"}
			if !slices.Equal(actions, want) {
				t.Fatalf("toolbar dispatched %v, want %v", actions, want)
			}
			m.busy = "busy"
			tt.Frame()
			click(labels.check)
			click(labels.more)
			click(labels.add)
			if !slices.Equal(actions, want) || tt.Menu() != nil {
				t.Fatal("busy toolbar accepted an action", actions, tt.Menu())
			}
			m.busy, m.loadErr = "", errors.New("offline")
			tt.Frame()
			click(labels.more)
			click(labels.add)
			tt.Key(ui.Ctrl, ui.KeyN)
			if !slices.Equal(actions, want) || tt.Menu() != nil {
				t.Fatal("could create tasks while offline", actions, tt.Menu())
			}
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
