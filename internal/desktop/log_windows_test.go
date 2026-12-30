package desktop

import (
	"fmt"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/egoist/mygo/ui"
)

func TestLogDraft(t *testing.T) {
	for _, size := range []string{"", "0", "1B", "1024", "1025", "001mib", "9223372036854775807"} {
		cfg := config.Config{Executable: "D:/worker.exe", LogRotateSize: size}
		e := newImportEditor("worker", cfg)
		_, got, err := e.result()
		if err != nil || got.LogRotateSize != size || got.LogTimestamp != "" || got.LogRotate != "" ||
			got.LogRotateInterval != "" || got.LogRotateKeep != "" || e.dirty() {
			t.Errorf("reopening %q changed log settings: %+v, %v", size, got, err)
		}
	}
	cfg := config.Config{Executable: "D:/worker.exe", LogRotate: "online", LogRotateSize: "2048"}
	e := newTaskEditor("worker", cfg)
	e.logs.amount, e.logs.unit = "2048", "B"
	if _, saved, err := e.result(); err != nil || e.dirty() || saved.LogRotateSize != cfg.LogRotateSize {
		t.Errorf("changing units without changing the limit modified the task: %+v, %v", saved, err)
	}
	for _, invalid := range []logInput{
		{mode: "online", amount: "0", interval: "off", keep: "5"},
		{mode: "startup", amount: "-1", unit: "MiB", keep: "5"},
		{mode: "startup", amount: "10Ki", unit: "B", keep: "5"},
		{mode: "online", amount: "8589934592", unit: "GiB", keep: "5"},
		{mode: "online", amount: "10", unit: "MiB", keep: "-1"},
		{mode: "online", amount: "10", unit: "MiB", keep: ""},
		{timestamp: "stdout", amount: "10", unit: "MiB", keep: "0"},
	} {
		e := newTaskEditor("worker", config.Config{Executable: "D:/worker.exe", Stdout: "D:/out", Stderr: "D:/OUT"})
		e.logs = invalid
		if _, _, err := e.result(); err == nil || !e.dirty() || e.page != pageStreams {
			t.Errorf("invalid log settings %+v: expected an error on the Streams page, got %v on %d", invalid, err, e.page)
		}
	}
}

func TestLogEditor(t *testing.T) {
	defer i18n.Set("zh-CN")
	for _, lang := range []string{"en-US", "zh-CN"} {
		i18n.Set(lang)
		for _, modern := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/modern=%t", lang, modern), func(t *testing.T) {
				testLogEditor(t, modern)
			})
		}
	}
}

func testLogEditor(t *testing.T, modern bool) {
	msg := i18n.Text()
	size := fmt.Sprintf(msg.GUIInputLabel, msg.AppLabelLogRotateSize)
	keep := fmt.Sprintf(msg.GUIInputLabel, msg.AppLabelLogRotateKeep)
	e := newTaskEditor("worker", config.Config{Executable: "D:/worker.exe", Stdout: "D:/out", Stderr: "D:/err"})
	d := editDialog{parent: newManager(), action: "edit", form: e}
	tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); d.content(c) }, 644, 516)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v, %v", label, err, tt.Texts())
		}
	}
	typeIn := func(label, value string) {
		t.Helper()
		click(label)
		tt.Key(ui.Ctrl, ui.KeyA)
		tt.Type(value)
	}
	click(msg.GUIStreams)
	click(msg.GUILogSizeUnit)
	if d.dirty() || tt.HasText("GiB") || !tt.HasText(msg.GUILogRotateHint) {
		t.Fatal("unexpected defaults", tt.Texts())
	}
	click(msg.GUILogSelectTimestamp)
	click(msg.GUILogBoth)
	click(msg.GUILogSelectMode)
	click(msg.GUILogOnline)
	typeIn(size, "0")
	if !tt.HasText(msg.AppLogRotateCondition) {
		t.Fatal("missing threshold validation", tt.Texts())
	}
	click(msg.GUILogSelectInterval)
	click(msg.GUILogWeekly)
	typeIn(size, "8")
	click(msg.GUILogSizeUnit)
	click("GiB")
	typeIn(keep, "7")
	for _, scale := range []float32{1, 1.25} {
		tt.SetPreferences(ui.Preferences{TextScale: scale})
		tt.Frame()
		for _, label := range []string{msg.GUILogSelectTimestamp, msg.GUILogSelectMode, size, msg.GUILogSizeUnit, msg.GUILogSelectInterval, keep} {
			r, found := tt.Find(label)
			if !found || r.X < 30 || r.X+r.W > 614 || r.Y+r.H > 462 || r.W < 80 {
				t.Errorf("control %q clipped at scale %v: %v", label, scale, r)
			}
		}
	}
	for _, mode := range []string{"online", "off", "startup"} {
		if mode != "online" {
			click(msg.GUILogSelectMode)
			click(optionLabel(mode, rotationOptions()))
		}
		_, got, err := d.result()
		if err != nil || !d.dirty() || got.LogTimestamp != "both" || got.RotationMode() != mode ||
			got.LogRotateSize != "8GiB" || got.LogRotateInterval != "weekly" || got.LogRotateKeep != "7" {
			t.Fatalf("mode %q settings %+v: %v", mode, got, err)
		}
	}
	typeIn(size, "invalid")
	click(msg.GUILogSelectMode)
	click(msg.AppAutoOff)
	if _, got, err := d.result(); err != nil || got.LogRotateSize != "" || got.LogRotateKeep != "7" {
		t.Fatalf("invalid size blocked saving or cleared valid settings: %+v, %v", got, err)
	}
}

func TestLogSettingsPending(t *testing.T) {
	m := newManager()
	tasks := exampleTasks()
	tasks[0].Config.LogTimestamp, tasks[0].Config.LogRotate = "stdout", "startup"
	tasks[0].Config.LogRotateInterval = "daily"
	m.setTasks(tasks, "")
	m.page = detailProcess
	d := &instance.Details{ConfigState: instance.ConfigPending, ChangedKeys: []string{"log-rotate-size"}}
	m.instances = map[string]*instance.Details{m.current().Name: d}
	tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, true); m.content(c) }, 904, 700)
	msg := i18n.Text()
	for _, text := range []string{msg.AppLabelLogTimestamp, msg.GUILogStartup, "50 MiB", msg.GUILogDaily, msg.GUIUnlimited, msg.GUILogPending} {
		if !tt.HasText(text) {
			t.Error(text, tt.Texts())
		}
	}
	d.ChangedKeys = []string{"restart"}
	tt.Frame()
	if tt.HasText(msg.GUILogPending) {
		t.Fatal("unrelated restart changes marked log settings as pending")
	}
}
