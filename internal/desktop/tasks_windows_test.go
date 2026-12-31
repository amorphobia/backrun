package desktop

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo/ui"
)

func TestTaskActions(t *testing.T) {
	for _, modern := range []bool{true, false} {
		m := newManager()
		m.setTasks(exampleTasks(), "")
		m.showArgs, m.showEnv = true, true
		m.checks = []core.CheckResult{{Key: "executable"}}
		var actions []string
		m.dispatch = func(command string, task scheduler.Task) {
			actions = append(actions, command+" "+task.Name)
		}
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 704, 380)
		rightClick := func(name string) {
			t.Helper()
			if err := tt.RightClick(name); err != nil || len(tt.Menu()) == 0 || m.current().Name != name {
				t.Fatalf("right click %q, selected %q, menu %v: %v", name, m.current().Name, tt.Menu(), err)
			}
		}
		rightClick("日志归档")
		if m.showArgs || m.showEnv || m.checks != nil {
			t.Fatal("right click kept sensitive fields or stale check")
		}
		if err := tt.ChooseMenuItem("重命名…"); err != nil {
			t.Fatal(err)
		}
		rightClick("资料同步")
		for _, label := range []string{"启动", "重命名…", "删除…"} {
			if !slices.Contains(tt.Menu(), label) || tt.ChooseMenuItem(label) == nil {
				t.Fatalf("expected disabled %s in menu %v", label, tt.Menu())
			}
		}
		if err := tt.ChooseMenuItem("复制…"); err != nil {
			t.Fatal(err)
		}
		rightClick("资料同步")
		if err := tt.ChooseMenuItem("停止"); err != nil {
			t.Fatal(err)
		}
		for _, label := range []string{"复制…", "日志归档", "编辑…", "复制…", "重命名…", "导出…", "删除…"} {
			if err := tt.Click(label); err != nil {
				t.Fatalf("click %q (modern %t): %v", label, modern, err)
			}
		}
		want := []string{"rename 日志归档", "copy 资料同步", "stop 资料同步", "copy 资料同步",
			"edit 日志归档", "copy 日志归档", "rename 日志归档", "export 日志归档", "remove 日志归档"}
		if !slices.Equal(actions, want) {
			t.Fatalf("actions %q, want %q", actions, want)
		}
		m.busy = "正在处理…"
		tt.Frame()
		rightClick("日志归档")
		if tt.ChooseMenuItem("复制…") == nil || tt.ChooseMenuItem("启动") == nil {
			t.Fatal("context menu allowed a second operation while busy")
		}
		tt.CloseMenu()
		m.busy = ""
		tt.Frame()
		rightClick("日志归档")
		// A refresh replacing this row must never retarget an open menu.
		replacement := exampleTasks()
		replacement[1].Name = "新任务"
		m.setTasks(replacement, "")
		tt.Frame()
		_ = tt.ChooseMenuItem("删除…")
		if !slices.Equal(actions, want) {
			t.Fatal("dispatched a stale menu action", actions)
		}

		// Even if the list is replaced directly, a same-name row still
		// dispatches the definition on which the user opened the menu.
		m.setTasks(exampleTasks(), "")
		tt.Frame()
		rightClick("日志归档")
		original := m.current()
		var chosen scheduler.Task
		m.dispatch = func(command string, task scheduler.Task) {
			if command == "start" {
				chosen = task
			}
		}
		replacement = exampleTasks()
		replacement[1].Config.Executable = `C:\Tools\replacement.exe`
		m.setTasks(replacement, "")
		tt.Frame()
		if err := tt.ChooseMenuItem("启动"); err != nil || !chosen.SameDefinition(original) {
			t.Fatalf("start dispatched %q, want %q: %v", chosen.Config.Executable, original.Config.Executable, err)
		}
	}
}

func TestTaskMenuRefresh(t *testing.T) {
	for _, modern := range []bool{true, false} {
		m := newManager()
		m.setTasks(exampleTasks(), "")
		var reads []func(taskRefresh)
		m.readTasks = func(done func(taskRefresh)) { reads = append(reads, done) }
		var actions []string
		var chosen scheduler.Task
		m.dispatch = func(command string, task scheduler.Task) {
			actions = append(actions, command)
			chosen = task
		}
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 704, 380)
		open := func() {
			t.Helper()
			if err := tt.RightClick("日志归档"); err != nil || len(tt.Menu()) == 0 {
				t.Fatal("opening task menu", err)
			}
		}
		m.nextRefresh = tt.Now().Add(100 * time.Millisecond)
		tt.Frame()
		open()
		tt.Advance(200 * time.Millisecond)
		tt.Key(0, ui.KeyF5)
		tt.Frame()
		if button, ok := tt.AccessByRole(ui.RoleButton, "刷新"); !ok || !button.Disabled {
			t.Fatalf("expected disabled refresh button with menu open, found=%t", ok)
		}
		// A toolbar action posted just before the menu opened must also
		// leave the user's message and cached details alone.
		m.message = "saved"
		m.perform("refresh", scheduler.Task{})
		if len(actions) != 0 || len(reads) != 0 || tt.Menu() == nil || m.message != "saved" {
			t.Fatalf("refresh while open: actions %v, reads %d, menu %v", actions, len(reads), tt.Menu())
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if len(reads) != 1 || tt.Menu() != nil {
			t.Fatalf("expected one overdue poll after dismissal, got %d", len(reads))
		}

		// The outstanding read finishes while a second menu is open.
		open()
		original := m.current()
		replacement := exampleTasks()
		replacement[1].Config.Executable = `C:\Tools\replacement.exe`
		reads[0](taskRefresh{tasks: replacement, paths: supervisorPaths{exe: "new"}})
		tt.Frame()
		if !m.current().SameDefinition(original) || m.paths.exe != "" {
			t.Fatal("published part of the new snapshot while the menu was open")
		}
		if err := tt.ChooseMenuItem("启动"); err != nil || !chosen.SameDefinition(original) {
			t.Fatal("menu lost original definition", err)
		}
		tt.Frame()
		if !m.current().SameDefinition(replacement[1]) || m.paths.exe != "new" || len(reads) != 1 {
			t.Fatal("held result was lost or a second poll started")
		}
		tt.Key(0, ui.KeyF5)
		if err := tt.Click("刷新"); err != nil || !slices.Equal(actions, []string{"start", "refresh", "refresh"}) {
			t.Fatal("manual refresh did not resume", actions, err)
		}
	}
}

func TestTaskMenuPendingRefresh(t *testing.T) {
	for _, action := range []string{"cancel", "start"} {
		t.Run(action, func(t *testing.T) {
			m := newManager()
			m.setTasks(exampleTasks(), "")
			var reads []func(taskRefresh)
			m.readTasks = func(done func(taskRefresh)) { reads = append(reads, done) }
			m.dispatch = func(command string, task scheduler.Task) {
				if command != action {
					t.Fatalf("unexpected action %q", command)
				}
				m.queuedActions++ // the posted action runs after the menu closes
			}
			applied := 0
			m.refreshThen("", func() { applied++ })
			tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, true); m.content(c) }, 704, 380)
			if err := tt.RightClick("日志归档"); err != nil || tt.Menu() == nil {
				t.Fatal("opening task menu", err)
			}
			reads[0](taskRefresh{tasks: exampleTasks()[:1]})
			tt.Frame()
			if action == "cancel" {
				tt.CloseMenu()
				tt.Frame()
				if applied != 1 || len(m.tasks) != 1 || len(reads) != 1 || m.refreshing {
					t.Fatal("cancellation did not release the pending result exactly once")
				}
				return
			}
			if err := tt.ChooseMenuItem("启动"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			m.queuedActions--
			m.busy = "starting"
			tt.Frame()
			if applied != 0 || len(m.tasks) != 2 || len(reads) != 1 {
				t.Fatal("published pending result before the write completed")
			}
			m.busy = ""
			m.refresh("")
			tt.Frame()
			reads[1](taskRefresh{tasks: exampleTasks(), paths: supervisorPaths{exe: "latest"}})
			tt.Frame()
			if applied != 0 || len(reads) != 2 || m.paths.exe != "latest" || m.refreshing {
				t.Fatal("the operation's refresh did not supersede the pending result")
			}
		})
	}
}

func TestCopyDialog(t *testing.T) {
	task := exampleTasks()[0]
	d := editDialog{action: "copy", original: task, form: newTaskEditor("", core.CopyConfig(task))}
	tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, true); d.content(c) }, 534, 320)
	if d.dirty() || d.form.fixedName || d.form.name != "" || d.form.draft.Autostart ||
		!tt.HasText("共用原任务的日志文件") || tt.HasText("当前进程") {
		t.Fatal("unexpected copy draft", tt.Texts())
	}
	tt.Key(ui.Ctrl, ui.KeyS)
	tt.Type("资料同步副本")
	name, cfg, err := d.result()
	if err != nil || name != "资料同步副本" || !d.dirty() || !reflect.DeepEqual(cfg, core.CopyConfig(task)) {
		t.Fatalf("copy snapshot %q %+v, err %v", name, cfg, err)
	}
	if strings.Contains(d.savedMessage(name, cfg), "重启") {
		t.Fatal("copying a running task should not prompt for restart")
	}
	if err := tt.Click("登录时自动启动"); err != nil || !d.form.draft.Autostart {
		t.Fatal("cannot opt in to autostart", err)
	}
	d.form.name, d.form.page = task.Name, pageStreams
	if _, _, disabled := d.footer(); !disabled {
		t.Fatal("copy allowed the original task name")
	}
	if _, _, err := d.result(); err == nil || d.form.page != pageBasic {
		t.Fatal("copy accepted the original name")
	}
}

func TestRenameDialog(t *testing.T) {
	task := exampleTasks()[1]
	task.Name = "Archive"
	d := editDialog{action: "rename", original: task}
	tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, false); d.content(c) }, 414, 182)
	if d.dirty() || !tt.HasText("Archive") || !tt.HasText("按原任务名称查询") {
		t.Fatal("unexpected rename dialog", tt.Texts())
	}
	tt.Type("archive")
	if _, _, err := d.result(); err == nil || !tt.HasText("大小写") {
		t.Fatal("accepted a case-only rename", tt.Texts())
	}
	tt.Key(ui.Ctrl, ui.KeyS)
	tt.Key(0, ui.KeyEnter)
	tt.Type("-2")
	if name, _, err := d.result(); err != nil || name != "archive-2" || !d.dirty() || tt.HasText("大小写") {
		t.Fatalf("rename %q, err %v: %v", name, err, tt.Texts())
	}
}
