package desktop

import (
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo/ui"
)

func TestStopDraft(t *testing.T) {
	for _, value := range []string{"", "1ns", "1.234567ms", "500ms", "10s", "60000ms", "1m30s", "26h", "2562047h47m16.854775807s"} {
		cfg := config.Config{Executable: `D:\worker.exe`, StopMethod: "auto", StopTimeout: value}
		e := newImportEditor("worker", cfg)
		if _, got, err := e.result(); err != nil || got.StopMethod != cfg.StopMethod || got.StopTimeout != value || e.dirty() {
			t.Errorf("reopening %q changed timeout to %q (%v): %v", value, got.StopTimeout, e.stop, err)
		}
	}
	for _, invalid := range []string{"", "0", "-2", "1h2", "20s", "1.2.3", "10000000000"} {
		e := newTaskEditor("worker", config.Config{Executable: `D:\worker.exe`})
		e.stop.amount = invalid
		if _, _, err := e.result(); err == nil || !e.dirty() || e.page != pageRestart {
			t.Errorf("invalid timeout %q was accepted or not flagged: %v", invalid, err)
		}
	}
}

func TestStopEditor(t *testing.T) {
	for _, modern := range []bool{false, true} {
		e := newTaskEditor("worker", config.Config{Executable: `D:\worker.exe`})
		d := editDialog{parent: newManager(), action: "edit", form: e}
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); d.content(c) }, 644, 516)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("click %q (modern %t): %v; %q", label, modern, err, tt.Texts())
			}
		}
		check := func(method string, timeout time.Duration, dirty bool) {
			t.Helper()
			_, saved, err := d.result()
			if err != nil || saved.StopMode() != method || saved.StopDelay() != timeout || d.dirty() != dirty {
				t.Fatalf("stop %+v, dirty %v: %+v, %v", e.stop, d.dirty(), saved, err)
			}
		}
		click("重启与停止")
		for _, scale := range []float32{1.25, 1} {
			tt.SetPreferences(ui.Preferences{TextScale: scale})
			tt.Frame()
			amount, a := tt.Find("停止超时数值")
			unit, u := tt.Find("停止超时单位")
			if !a || !u || unit.X <= amount.X+amount.W || unit.X+unit.W > 630 || unit.Y+unit.H > 462 {
				t.Fatalf("stop controls clipped, scale %.2f, modern %t: %v %v", scale, modern, amount, unit)
			}
		}
		check("auto", 10*time.Second, false)
		click("选择停止方式")
		click("发送 Ctrl+C")
		check("ctrl-c", 10*time.Second, true)
		click("选择停止方式")
		click("自动")
		check("auto", 10*time.Second, false)
		click("停止超时数值")
		tt.Key(ui.Ctrl, ui.KeyA)
		tt.Type("500")
		click("停止超时单位")
		click("毫秒")
		click("选择停止方式")
		click("直接终止")
		check("force", 500*time.Millisecond, true)
		_ = tt.Click("停止超时数值")
		tt.Type("3")
		_ = tt.Click("停止超时单位")
		if tt.HasText("小时") {
			t.Fatal("force opened the timeout units")
		}
		click("选择停止方式")
		click("关闭窗口")
		check("wm-close", 500*time.Millisecond, true)
	}
}

func TestStopActions(t *testing.T) {
	for _, modern := range []bool{false, true} {
		m := newManager()
		m.setTasks(exampleTasks(), "")
		task := m.current()
		live := &instance.Details{Runtime: instance.Runtime{Phase: instance.Running, StopMethod: "ctrl-c", StopTimeout: "30s"}}
		m.instances = map[string]*instance.Details{task.Name: live}
		var action string
		m.dispatch = func(a string, task scheduler.Task) { action = a + " " + task.Name }
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 704, 380)
		if !tt.HasText("发送 Ctrl+C，超时 30s") || !tt.HasText("自动，超时 10s") {
			t.Fatal("live and saved stop modes", tt.Texts())
		}
		m.stopping, m.busy = &pendingStop{name: task.Name}, "处理中"
		tt.Frame()
		if !tt.HasText("正在停止") || tt.HasText("首进程运行中") || live.Phase != instance.Running {
			t.Fatal("pending operation lost its stopping state or changed the live snapshot", tt.Texts())
		}
		m.tasks[1].State = "Running"
		tt.Frame()
		if err := tt.RightClick(m.tasks[1].Name); err != nil || tt.ChooseMenuItem("强制停止") == nil {
			t.Fatal("allowed force on a different running task while busy", err)
		}
		tt.CloseMenu()
		m.tasks[1].State = "Ready"
		tt.Frame()
		if err := tt.RightClick(task.Name); err != nil {
			t.Fatal(err)
		}
		if tt.ChooseMenuItem("编辑…") == nil || tt.ChooseMenuItem("停止") == nil || tt.ChooseMenuItem("重启") == nil {
			t.Fatal("allowed reentry while waiting on a stop")
		}
		if err := tt.ChooseMenuItem("强制停止"); err != nil || action != "escalate-stop "+task.Name {
			t.Fatal("force must only signal the pending stop", action, err)
		}
		m.stopping.forcing = true
		tt.Frame()
		if err := tt.RightClick(task.Name); err != nil || tt.ChooseMenuItem("强制停止") == nil {
			t.Fatal("allowed duplicate escalation", err)
		}
		tt.CloseMenu()
		m.stopping, m.busy = nil, ""
		live.Phase = instance.Stopping
		tt.Frame()
		if !tt.HasText("正在停止") {
			t.Fatal("missing stopping state", tt.Texts())
		}
		if err := tt.RightClick(task.Name); err != nil {
			t.Fatal(err)
		}
		if tt.ChooseMenuItem("停止") == nil || tt.ChooseMenuItem("重启") == nil {
			t.Fatal("requested a second stop or restart")
		}
		if err := tt.ChooseMenuItem("强制停止"); err != nil || action != "force-stop "+task.Name {
			t.Fatal("force stop", action, err)
		}
		if err := tt.RightClick("日志归档"); err != nil || tt.ChooseMenuItem("强制停止") == nil {
			t.Fatal("allowed forcing a stopped task", err)
		}
	}
}
