package desktop

import (
	"reflect"
	"slices"
	"strings"
	"testing"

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
