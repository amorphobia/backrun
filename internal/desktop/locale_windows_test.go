package desktop

import (
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo/ui"
)

func TestEnglishManager(t *testing.T) {
	i18n.Set("en-US")
	defer i18n.Set("zh-CN")

	for _, modern := range []bool{true, false} {
		m := newManager()
		task := scheduler.Task{Name: "Worker", State: "Running", Config: config.Config{
			Executable:  "D:\\worker.exe",
			Arguments:   []string{"--private"},
			Environment: []config.EnvVar{{Name: "MODE", Value: "private-value"}},
		}}
		m.setTasks([]scheduler.Task{task}, "")
		var action string
		m.dispatch = func(a string, _ scheduler.Task) { action = a }
		m.events.read = func(q eventlog.Query, done func([]eventlog.Entry, error)) { done(nil, nil) }
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 704, 380)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("%s (modern=%t): %v %v", label, modern, err, tt.Texts())
			}
		}
		for _, scale := range []float32{1, 1.25} {
			tt.SetPreferences(ui.Preferences{TextScale: scale})
			for _, label := range []string{"New", "Import…", "Check all…", "Refresh", "Edit…", "Copy…", "Rename…", "Export…", "Delete…"} {
				button, ok := tt.AccessByRole(ui.RoleButton, label)
				r := button.Bounds
				if !ok || r.X < 12 || r.X+r.W > 692 || r.W <= 0 || r.Y+r.H > 380 {
					t.Fatalf("button %q clipped at %v (modern=%t): %+v", label, scale, modern, r)
				}
			}
		}
		click("Check all…")
		if action != "check-all" || !tt.HasText("Automatic, timeout 10s") {
			t.Fatal(action, tt.Texts())
		}
		if err := tt.RightClick(task.Name); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("Force stop"); err != nil || action != "force-stop" {
			t.Fatal(action, err)
		}
		click("Launch")
		if !tt.HasText("1 argument") || !tt.HasText("1 rule") || tt.HasText("private") {
			t.Fatal(tt.Texts())
		}
		click("Show values")
		if !tt.HasText("MODE=private-value") || tt.HasText("--private") {
			t.Fatal(tt.Texts())
		}
		click("Checks")
		click("Run checks")
		if action != "check" {
			t.Fatal(action)
		}
		click("Events")
		click("Backrun")
		if !m.events.current.query.System || !tt.HasText("No events yet") {
			t.Fatal(tt.Texts())
		}
	}
}

func TestEnglishEditor(t *testing.T) {
	i18n.Set("en-US")
	defer i18n.Set("zh-CN")
	for _, modern := range []bool{true, false} {
		cfg := config.Config{Executable: "D:\\worker.exe", Autostart: true, AutostartDelay: 2 * time.Minute, Environment: []config.EnvVar{{Name: "MODE", Value: "private-value"}}}
		e := newTaskEditor("Worker", cfg)
		d := editDialog{parent: newManager(), action: "edit", form: e}
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); d.content(c) }, 534, 320)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("%s (modern=%t): %v %v", label, modern, err, tt.Texts())
			}
		}
		tt.SetPreferences(ui.Preferences{TextScale: 1.25})
		for _, label := range []string{"General", "Restart and stop", "Streams", "Environment", "Logon delay unit", "Save", "Cancel"} {
			b, ok := tt.Find(label)
			if !ok || b.X+b.W > 534 || b.Y+b.H > 320 {
				t.Fatalf("%q clipped (modern=%t): %+v", label, modern, b)
			}
		}
		if d.dirty() {
			t.Fatal("opening a translated draft changed it")
		}
		tt.SetSize(644, 516)
		click("Logon delay unit")
		click("hr")
		click("Restart and stop")
		click("Select stop method")
		click("Close windows")
		click("Stop timeout unit")
		click("ms")
		click("On failure")
		click("Streams")
		if !tt.HasText("Standard output") {
			t.Fatal(tt.Texts())
		}
		click("Environment")
		if tt.HasText("private-value") {
			t.Fatal("revealed a hidden value")
		}
		click("Action")
		click("Unset")
		_, saved, err := d.result()
		if err != nil || !d.dirty() || saved.AutostartDelay != 2*time.Hour || saved.StopMethod != "wm-close" ||
			saved.StopDelay() != 10*time.Millisecond || saved.Restart != "on-failure" || saved.Environment[0] != (config.EnvVar{Name: "MODE", Unset: true}) {
			t.Fatalf("unexpected settings %+v: %v", saved, err)
		}
	}
}
