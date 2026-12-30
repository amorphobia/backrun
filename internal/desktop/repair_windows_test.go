package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo/ui"
)

func TestSupervisorPathActions(t *testing.T) {
	defer i18n.Set("zh-CN")
	for _, locale := range []string{"zh-CN", "en-US"} {
		i18n.Set(locale)
		msg := i18n.Text()
		for _, modern := range []bool{true, false} {
			for _, tc := range []struct{ action, label, level, notice string }{
				{"repair", msg.AppRepair, "error", msg.GUIRepairMissing},
				{"rebind", msg.AppRebind, "warning", msg.GUIRepairOther},
			} {
				t.Run(fmt.Sprintf("%s/%v/%s", locale, modern, tc.action), func(t *testing.T) {
					task := exampleTasks()[0]
					target := "D:\\Current Backrun\\backrun.exe"
					m := newManager()
					m.paths = supervisorPaths{exe: target, actions: map[string]string{task.Command: tc.action}}
					m.instances = map[string]*instance.Details{task.Name: {VersionState: instance.VersionSame, Phase: instance.Running}}
					m.setTasks([]scheduler.Task{task}, "")
					var called int
					m.dispatch = func(action string, snapshot scheduler.Task) {
						if action != tc.action || !snapshot.SameDefinition(task) || !snapshot.Active() {
							t.Fatalf("unexpected operation: %s %s", action, snapshot.Name)
						}
						called++
					}
					tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 920, 720)
					if !tt.HasText(task.Command) || !tt.HasText(target) || !tt.HasText(tc.notice) {
						t.Fatalf("missing path details: %v", tt.Texts())
					}
					if err := tt.Click(tc.label); err != nil || called != 1 {
						t.Fatalf("overview: %v calls=%d", err, called)
					}
					m.page = detailCheck
					m.checks = []core.CheckResult{
						{Key: "supervisor", Level: tc.level, Message: "diagnosis", Path: task.Command},
						{Key: "executable", Level: "error", Message: "other problem", Path: task.Command},
					}
					tt.SetSize(704, 380)
					tt.SetPreferences(ui.Preferences{TextScale: 1.25})
					tt.Frame()
					if !tt.HasText(task.Command) || !tt.HasText(target) {
						t.Fatal(tt.Texts())
					}
					if err := tt.Click(tc.label); err != nil || called != 2 {
						t.Fatalf("checks: %v calls=%d texts=%v", err, called, tt.Texts())
					}
					m.busy = "writing"
					tt.Frame()
					_ = tt.Click(tc.label)
					if called != 2 {
						t.Fatal("accepted another write")
					}
					m.busy = ""
					delete(m.paths.actions, task.Command)
					tt.Frame()
					if _, ok := tt.AccessByRole(ui.RoleButton, tc.label); ok {
						t.Fatal("offered a stale path change")
					}
					m.page = detailOverview
					task.Command = target
					m.setTasks([]scheduler.Task{task}, "")
					m.paths.actions[target] = ""
					m.instances[task.Name].VersionState = instance.VersionDifferent
					tt.Frame()
					if _, ok := tt.AccessByRole(ui.RoleButton, tc.label); ok || !tt.HasText(msg.GUIRepairNext) {
						t.Fatalf("build mismatch alone should not allow a path update: %v", tt.Texts())
					}
				})
			}
		}
	}
}

func TestRepairOnlyReportedPaths(t *testing.T) {
	dir := t.TempDir()
	missing, other := filepath.Join(dir, "missing.exe"), filepath.Join(dir, "old.exe")
	if err := os.WriteFile(other, []byte("another copy"), 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	tasks := []scheduler.Task{
		{Name: "stopped", State: "Ready", Command: missing},
		{Name: "live", State: "Running", Command: missing},
		{Name: "other", State: "Running", Command: other},
		{Name: "same", State: "Ready", Command: exe},
		{Name: "unknown", Command: "invalid"},
	}
	paths := inspectSupervisors(tasks)
	report := core.CheckAll(tasks, 0)
	broken := paths.broken(tasks, report)
	if len(broken) != 2 || paths.actions[other] != "rebind" || paths.exe != exe {
		t.Fatalf("bad candidates: %+v", paths)
	}
	report.Tasks[0].Checks = nil
	if subset := paths.broken(tasks, report); len(subset) != 1 || subset[0].Name != "live" {
		t.Fatal("included a path that was not reported as broken")
	}
	var calls int
	save := func(task scheduler.Task, action string) error {
		if task.Command != missing || action != "repair" {
			t.Fatalf("unsafe action: %s %s", task.Name, action)
		}
		calls++
		if task.Name == "stopped" {
			return errors.New("changed")
		}
		return nil
	}
	if _, err := repairBatch(broken, save); err == nil || calls != 2 || !strings.Contains(err.Error(), "stopped") || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("partial failure: %d, %v", calls, err)
	}
	if result, err := repairBatch(broken[1:], save); err != nil || result != fmt.Sprintf(i18n.Text().GUIRepairAllDone, 1) {
		t.Fatalf("success: %s, %v", result, err)
	}
}

func TestBatchRepairControls(t *testing.T) {
	defer i18n.Set("zh-CN")
	for _, locale := range []string{"zh-CN", "en-US"} {
		i18n.Set(locale)
		msg := i18n.Text()
		d := checkDialog{selected: -1, target: "C:\\new\\backrun.exe", broken: exampleTasks()}
		var action string
		tt := ui.NewTester(func(c *ui.Context) {
			applyTheme(c, true)
			if a := d.content(c); a != "" {
				action = a
			}
		}, 534, 248)
		label := fmt.Sprintf(msg.GUIRepairAll, 2)
		for _, scale := range []float32{1, 1.25} {
			tt.SetPreferences(ui.Preferences{TextScale: scale})
			var right float32
			for _, text := range []string{msg.GUIRecheck, label, msg.GUIViewTask, msg.GUIClose} {
				b, ok := tt.AccessByRole(ui.RoleButton, text)
				if !ok || b.Bounds.X < right || b.Bounds.X+b.Bounds.W > 534 || b.Bounds.Y+b.Bounds.H > 248 {
					t.Fatalf("%s: %v, %v", text, b.Bounds, tt.Texts())
				}
				right = b.Bounds.X + b.Bounds.W
			}
		}
		if !tt.HasText(d.target) {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click(label); err != nil || action != "repair" {
			t.Fatalf("unexpected result %s, %v", action, err)
		}
		action = ""
		d.writing, d.loading = true, true
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		if action != "" {
			t.Fatal("closed while writing")
		}
		d.writing, d.loading = false, false
		d.broken = nil
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleButton, label); ok {
			t.Fatal("offered repair with no broken paths")
		}
	}
}
