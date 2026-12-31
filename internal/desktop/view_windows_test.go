package desktop

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/resultcode"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo/ui"
)

func exampleTasks() []scheduler.Task {
	result := uint32(0)
	cfg := config.Config{Description: "同步工作目录与本地归档", Executable: "D:\\Apps\\Sync\\sync.exe",
		Autostart: true, Arguments: []string{"--profile", "Work Files", "--verbose", ""},
		Environment: []config.EnvVar{{Name: "MODE", Value: "private-setting"}, {Name: "PATH", Value: "%PATH%;D:\\bin", Expand: true}},
		Restart:     "on-failure", Stdout: "D:\\Logs\\sync.log"}
	return []scheduler.Task{
		{Name: "资料同步", State: "Running", Config: cfg, Command: "D:\\Tools\\backrun.exe", LastRun: "2026-12-27 09:12:06", LastResult: &result},
		{Name: "日志归档", State: "Ready", Config: config.Config{Executable: "C:\\Tools\\Archive\\archive.exe"}},
	}
}

func TestDemandStartActions(t *testing.T) {
	defer i18n.Set("zh-CN")
	for _, locale := range []string{"zh-CN", "en-US"} {
		i18n.Set(locale)
		t.Run(locale, checkDemandStartActions)
	}
}

func checkDemandStartActions(t *testing.T) {
	msg := i18n.Text()
	for _, modern := range []bool{true, false} {
		for _, task := range exampleTasks() {
			task.DemandStartDisabled = true
			m := newManager()
			m.setTasks([]scheduler.Task{task}, "")
			m.instances = map[string]*instance.Details{task.Name: {ConfigState: instance.ConfigPending}}
			var action string
			m.dispatch = func(command string, _ scheduler.Task) { action = command }
			tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 904, 650)
			if !tt.HasText(msg.AppDemandStartDisabled) || task.Active() && !tt.HasText(msg.GUIPending) {
				t.Fatalf("missing overview or pending notice: %v", tt.Texts())
			}
			restart := msg.GUIRestart
			if task.Active() {
				restart = msg.GUIRestartNow
			}
			for _, label := range []string{msg.GUIStart, restart} {
				if button, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !button.Disabled {
					t.Fatalf("expected disabled %q button for %s", label, task.State)
				}
			}
			if err := tt.RightClick(task.Name); err != nil || len(tt.Menu()) == 0 {
				t.Fatalf("missing task menu: %v", err)
			}
			for _, label := range []string{msg.GUIStart, restart} {
				if !slices.Contains(tt.Menu(), label) || tt.ChooseMenuItem(label) == nil || action != "" {
					t.Fatalf("expected disabled %q in menu for %s: %v", label, task.State, tt.Menu())
				}
			}
			if task.Active() {
				if err := tt.ChooseMenuItem(msg.GUIForceStop); err != nil || action != "force-stop" {
					t.Fatalf("force stop: %q, %v", action, err)
				}
				if err := tt.Click(msg.GUIStop); err != nil || action != "stop" {
					t.Fatalf("stop: %q, %v", action, err)
				}
			}
		}
	}
}

func TestManagerSelection(t *testing.T) {
	m := newManager()
	tasks := exampleTasks()
	m.setTasks(tasks, "")
	m.page = 1
	m.setTasks([]scheduler.Task{tasks[1], tasks[0]}, "")
	if m.selected != 1 || m.page != 1 {
		t.Fatal("refresh lost selection")
	}
	m.checks = []core.CheckResult{{Key: "executable"}}
	m.showArgs, m.showEnv = true, true
	m.setTasks(tasks, "")
	if !m.showArgs || !m.showEnv {
		t.Fatal("refresh hid an unchanged preview")
	}
	changed := tasks[0]
	changed.Config.Environment = []config.EnvVar{{Name: "MODE", Value: "changed"}}
	m.setTasks([]scheduler.Task{changed, tasks[1]}, "")
	if m.showArgs || m.showEnv || m.checks != nil || m.page != 1 {
		t.Fatal("new definition retained sensitive preview or stale check")
	}
	m.showArgs, m.showEnv = true, true
	m.setTasks(tasks, "日志归档")
	if m.selected != 1 || m.page != 0 || m.showArgs || m.showEnv {
		t.Fatal("new selection did not reset detail state")
	}
	m.setTasks(tasks[:1], "")
	if m.selected != 0 {
		t.Fatal("removed task still selected")
	}
	m.setTasks(nil, "")
	if m.selected != -1 || m.current().Name != "" {
		t.Fatal("stale selection in empty list")
	}
}

func TestOverviewLastResult(t *testing.T) {
	m := newManager()
	task := exampleTasks()[1]
	tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, true); m.content(c) }, 850, 510)
	code := uint32(0xE0000068)
	task.LastResult = &code
	m.setTasks([]scheduler.Task{task}, "")
	tt.Frame()
	message := resultcode.Describe(&code)
	if message == nil || !tt.HasText(*message+"(0xE0000068)") {
		t.Fatal(tt.Texts())
	}
	// A refresh can change the result without changing the task definition.
	task.LastResult = new(uint32(23))
	m.setTasks([]scheduler.Task{task}, "")
	tt.Frame()
	if !tt.HasText("0x17") || tt.HasText(*message) {
		t.Fatal(tt.Texts())
	}
}

func TestTaskWindow(t *testing.T) {
	for _, modern := range []bool{true, false} {
		m := newManager()
		var action, name string
		m.dispatch = func(a string, t scheduler.Task) { action, name = a, t.Name }
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 850, 510)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("click %q (modern %t): %v; %v", label, modern, err, tt.Texts())
			}
		}
		if !tt.HasText("还没有任务") {
			t.Fatal(tt.Texts())
		}
		click("新建")
		if action != "add" {
			t.Error(action)
		}
		m.setTasks(exampleTasks(), "")
		tt.Frame()
		click("停止")
		if action != "stop" || name != "资料同步" {
			t.Errorf("action %s %s", action, name)
		}
		click("启动配置")
		allText := strings.Join(tt.Texts(), " ")
		if !strings.Contains(allText, "设置 MODE 展开 PATH") ||
			strings.Contains(allText, "private-setting") || strings.Contains(allText, "%PATH%") || strings.Contains(allText, "Work Files") {
			t.Errorf("unexpected detail %s", allText)
		}
		click("显示值")
		if !tt.HasText("MODE=private-setting") || !tt.HasText(`PATH=%PATH%;D:\bin`) || tt.HasText("Work Files") {
			t.Fatal("incorrect environment preview", tt.Texts())
		}
		click("隐藏值")
		if tt.HasText("private-setting") || tt.HasText("%PATH%") {
			t.Fatal("hidden environment still visible", tt.Texts())
		}
		click("显示")
		if !tt.HasText(formatArguments(exampleTasks()[0].Config.Arguments)) || tt.HasText("private-setting") {
			t.Fatal("arguments missing", tt.Texts())
		}
		click("显示值")
		click("日志归档")
		if m.current().Name != "日志归档" || m.showArgs || m.showEnv || !tt.HasText("继承") || tt.HasText("显示值") {
			t.Fatal("selection", m.selected, m.showArgs, m.showEnv, tt.Texts())
		}
		click("启动")
		if action != "start" || name != "日志归档" {
			t.Errorf("action %s %s", action, name)
		}
		click("编辑…")
		if action != "edit" || name != "日志归档" {
			t.Errorf("action %s %s", action, name)
		}
		click("运行检查")
		click("检查运行条件")
		if action != "check" {
			t.Error(action)
		}
		m.checks = []core.CheckResult{{Key: "executable", Level: "error", Message: "不存在"}}
		tt.Frame()
		if !tt.HasText("不存在") {
			t.Fatal(tt.Texts())
		}
		tt.SetSize(704, 380)
		tt.SetDark(true)
		tt.Key(0, ui.KeyF5)
		if action != "refresh" {
			t.Error(action)
		}
		m.loadErr = errors.New("调度器连接失败")
		tt.Frame()
		if !tt.HasText("无法读取任务") || tt.HasText("启动") {
			t.Fatal(tt.Texts())
		}
	}
}

func TestEnvironmentPreview(t *testing.T) {
	m := newManager()
	rules := []config.EnvVar{{Name: "PROXY", Unset: true}}
	tt := ui.NewTester(func(c *ui.Context) { m.environment(c, rules) }, 360, 300)
	if !strings.Contains(strings.Join(tt.Texts(), " "), "屏蔽 PROXY") || tt.HasText("显示值") {
		t.Fatal("unset has no value to reveal", tt.Texts())
	}
	value := "中文=a=b" + strings.Repeat("x", 90)
	rules = append(rules, config.EnvVar{Name: "EMPTY"}, config.EnvVar{Name: "MODE", Value: value})
	tt.Frame()
	action, hasAction := tt.Find("设置")
	name, hasName := tt.Find("EMPTY")
	if !hasAction || !hasName || action.X >= name.X || action.Y != name.Y {
		t.Fatal("hidden values should show action and name on the same row", tt.Texts())
	}
	if err := tt.Click("显示值"); err != nil {
		t.Fatal(err)
	}
	shown, ok := tt.Find("EMPTY=")
	if !ok || shown.X != name.X || shown.Y != name.Y || !tt.HasText("屏蔽") || !tt.HasText("PROXY") || tt.HasText("PROXY=") {
		t.Fatal("environment preview lost assignments", tt.Texts())
	}
	assignment := "MODE=" + value
	if err := tt.Click(assignment); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Key(ui.Ctrl, ui.KeyC)
	if tt.Clipboard() != assignment {
		t.Fatal("copying a wrapped assignment changed the value", tt.Clipboard())
	}
}

func TestInstanceOverview(t *testing.T) {
	for _, modern := range []bool{true, false} {
		m := newManager()
		tasks := exampleTasks()
		tasks[1].State = "Running"
		m.setTasks(tasks, "")
		pid := uint32(12008)
		start := time.Date(2026, 12, 27, 8, 1, 2, 0, time.Local)
		next := start.Add(70 * time.Second)
		m.instances = map[string]*instance.Details{
			tasks[0].Name: {Runtime: instance.Runtime{Phase: instance.Running, ProcessPID: &pid, SupervisorPID: 7744,
				StartedAt: start, UptimeSeconds: 65, RestartCount: 3, Version: "0.11.0", Revision: "abcdef012345", Modified: true}},
			tasks[1].Name: {Runtime: instance.Runtime{Phase: instance.Handoff, SupervisorPID: 8877, StartedAt: start, Version: "0.11.0"}},
		}
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 704, 380)
		check := func(labels ...string) {
			t.Helper()
			for _, label := range labels {
				if !tt.HasText(label) {
					t.Fatalf("missing %q (modern %t): %v", label, modern, tt.Texts())
				}
			}
		}
		check("首进程运行中", "PID 12008", "PID 7744", "0.11.0", "abcdef0-dirty", "本轮启动", "08:01:02", "00:01:05", "3 次")
		if tt.HasText("连续") || tt.HasText("本次延迟") {
			t.Fatal("legacy supervisor invented retry details", tt.Texts())
		}
		if err := tt.Click(tasks[1].Name); err != nil {
			t.Fatal(err)
		}
		check("后继进程运行中", "PID 8877")
		if tt.HasText("12008") || tt.HasText("7744") {
			t.Fatal("previous instance retained", tt.Texts())
		}

		count, limit := uint64(2), uint64(5)
		m.instances[tasks[1].Name] = &instance.Details{Runtime: instance.Runtime{Phase: instance.Waiting, SupervisorPID: 8877, StartedAt: start,
			UptimeSeconds: 65, NextRestartAt: &next, Version: "0.13.0", RestartCount: 17,
			ConsecutiveRestarts: &count, RestartLimit: &limit, RestartDelay: "20s"}}
		tt.Frame()
		check("等待自动重启", "上轮启动", "00:01:05", "下次重启", "08:02:12", "累计 17 次", "连续 2 / 5 次", "本次延迟 20s")
		delete(m.instances, tasks[1].Name)
		tt.Frame()
		check("运行实例", "配置状态", "未知")
		if tt.HasText("下次重启") || tt.HasText("8877") {
			t.Fatal("missing snapshot retained old details", tt.Texts())
		}
		tasks[1].State = "Ready"
		m.setTasks(tasks, "")
		tt.Frame()
		if tt.HasText("运行实例") || tt.HasText("运行阶段") || tt.HasText("配置状态") {
			t.Fatal("stopped task showed instance details", tt.Texts())
		}
	}
}

func TestPendingConfig(t *testing.T) {
	for _, modern := range []bool{true, false} {
		m := newManager()
		tasks := exampleTasks()
		task := tasks[0]
		m.setTasks(tasks, task.Name)
		live := &instance.Details{
			Runtime: instance.Runtime{Phase: instance.Running, StartedAt: time.Now(), SupervisorPID: 1234,
				Version: "0.11.0", Revision: "abcdef0"},
			ConfigState: instance.ConfigPending, ChangedKeys: []string{"arguments", "env"},
			VersionState: instance.VersionDifferent,
		}
		m.instances = map[string]*instance.Details{task.Name: live}
		var actions []string
		m.dispatch = func(action string, selected scheduler.Task) {
			actions = append(actions, action+" "+selected.Name)
		}
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 704, 380)
		for _, label := range []string{"待重启（启动参数、环境变量）", "配置已保存，重启任务后生效", "立即重启", "与监管器版本不同", instance.CurrentBuildText()} {
			if !tt.HasText(label) {
				t.Fatalf("missing %q (modern %t): %v", label, modern, tt.Texts())
			}
		}
		if len(actions) != 0 || tt.HasText("MODE") || tt.HasText("private-setting") || tt.HasText("Work Files") {
			t.Fatal("unexpected action or sensitive details", actions, tt.Texts())
		}
		if err := tt.Click("立即重启"); err != nil || len(actions) != 1 || actions[0] != "restart "+task.Name {
			t.Fatal("restart", err, actions)
		}
		if err := tt.Click(tasks[1].Name); err != nil {
			t.Fatal(err)
		}
		if tt.HasText("重启任务后生效") || tt.HasText("立即重启") || tt.HasText("本地版本") {
			t.Fatal("retained previous task's warning", tt.Texts())
		}
		m.setTasks(tasks, task.Name)
		live.ConfigState, live.ChangedKeys = instance.ConfigApplied, []string{}
		tt.Frame()
		if !tt.HasText("已生效") || tt.HasText("立即重启") || tt.HasText("重启任务后生效") || !tt.HasText("本地版本") {
			t.Fatal("applied configuration and different version are independent", tt.Texts())
		}
		live.VersionState, live.ConfigState = instance.VersionSame, instance.ConfigUnknown
		tt.Frame()
		if tt.HasText("本地版本") || tt.HasText("立即重启") || tt.HasText("已生效") || !tt.HasText("未知") {
			t.Fatal("missing comparison is not a mismatch", tt.Texts())
		}
	}
}

func TestSaveWithUnknownInstance(t *testing.T) {
	task := exampleTasks()[0]
	d := editDialog{original: task, parent: newManager()}
	cfg := task.Config
	cfg.Description, cfg.Autostart = "更新说明", false
	if strings.Contains(d.savedMessage(task.Name, cfg), "重启") {
		t.Fatal("scheduler-only edit prompted a restart")
	}
	cfg.Arguments = []string{"private"}
	if message := d.savedMessage(task.Name, cfg); !strings.Contains(message, "重启") || strings.Contains(message, "private") {
		t.Fatal("unexpected save notice", message)
	}
	d.original.State = "Ready"
	if strings.Contains(d.savedMessage(task.Name, cfg), "重启") {
		t.Fatal("stopped task prompted a restart")
	}
}
