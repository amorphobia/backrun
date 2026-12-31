package desktop

import (
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/egoist/mygo/ui"
)

func TestLogonDelayInput(t *testing.T) {
	for _, tc := range []struct {
		delay      time.Duration
		text, unit string
	}{
		{0, "0", "s"},
		{30 * time.Second, "30", "s"},
		{90 * time.Second, "90", "s"},
		{90 * time.Minute, "90", "m"},
		{2 * time.Hour, "2", "h"},
		{time.Hour + time.Second, "3601", "s"},
	} {
		got := newLogonDelayInput(tc.delay)
		if v, err := got.duration(); err != nil || v != tc.delay || got.amount != tc.text || got.unit != tc.unit {
			t.Errorf("delay %v became %+v, duration %v, err %v", tc.delay, got, v, err)
		}
	}
	e := newTaskEditor("资料同步", config.Config{Executable: `D:\tools\sync.exe`, Autostart: true})
	for _, amount := range []string{"", "-1", "1.5", "2m", "1m30", "10000000000"} {
		e.page = pageRestart
		e.logonDelay.amount = amount
		if _, _, err := e.result(); err == nil || !strings.Contains(err.Error(), "登录自启延迟") || e.page != pageBasic || !e.dirty() {
			t.Errorf("invalid amount %q did not flag the basic page: %v", amount, err)
		}
	}
}

func TestLogonDelayControls(t *testing.T) {
	for _, modern := range []bool{true, false} {
		task := exampleTasks()[0]
		task.Config.AutostartDelay = 90 * time.Second
		d := editDialog{parent: newManager(), action: "edit", original: task, form: newTaskEditor(task.Name, task.Config)}
		content := func(c *ui.Context) { applyTheme(c, modern); d.content(c) }
		tt := ui.NewTester(content, 534, 320)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("click %s: %v, controls %v", label, err, tt.Texts())
			}
		}
		check := func(wantEnabled bool, wantDelay time.Duration, dirty bool) config.Config {
			t.Helper()
			name, saved, err := d.result()
			if err != nil || name != task.Name || saved.Autostart != wantEnabled || saved.AutostartDelay != wantDelay || d.dirty() != dirty {
				t.Fatalf("config=%+v dirty=%v, err %v", saved, d.dirty(), err)
			}
			if strings.Contains(d.savedMessage(name, saved), "重启") {
				t.Fatal("changing the logon trigger required a restart")
			}
			return saved
		}
		replaceAmount := func(amount string) {
			t.Helper()
			click("登录自启延迟")
			tt.Key(ui.Ctrl, ui.KeyA)
			if amount == "" {
				tt.Key(0, ui.KeyBackspace)
			} else {
				tt.Type(amount)
			}
		}
		checkRecovery := func(delay time.Duration, dirty bool) {
			t.Helper()
			if _, _, err := d.result(); err == nil || !d.dirty() {
				t.Fatalf("enabled invalid delay %+v: dirty=%v, err=%v", d.form.logonDelay, d.dirty(), err)
			}
			click("登录时自动启动")
			check(false, delay, true)
			click("登录时自动启动")
			check(true, delay, dirty)
		}
		for _, scale := range []float32{1.25, 1} {
			tt.SetPreferences(ui.Preferences{TextScale: scale})
			tt.Frame()
			box, boxOK := tt.Find("登录时自动启动")
			value, valueOK := tt.Find("登录自启延迟")
			unit, unitOK := tt.Find("登录自启延迟单位")
			if !boxOK || !valueOK || !unitOK || box.X+box.W >= value.X || value.X+value.W >= unit.X || unit.X+unit.W > 534 || value.Y >= box.Y+box.H || box.Y >= unit.Y+unit.H || unit.Y+unit.H > 266 {
				t.Fatalf("not on a single visible row (scale %v): %v %v %v", scale, box, value, unit)
			}
		}
		check(true, 90*time.Second, false)
		click("登录时自动启动")
		_ = tt.Click("登录自启延迟")
		tt.Type("2")
		_ = tt.Click("登录自启延迟单位")
		if tt.HasText("小时") {
			t.Fatal("disabled units opened")
		}
		check(false, 90*time.Second, true)
		click("登录时自动启动")
		check(true, 90*time.Second, false)
		replaceAmount("")
		checkRecovery(90*time.Second, false)
		replaceAmount("2")
		click("登录自启延迟单位")
		click("分钟")
		check(true, 2*time.Minute, true)
		click("登录时自动启动")
		check(false, 2*time.Minute, true)
		click("登录时自动启动")
		click("登录自启延迟单位")
		click("小时")
		check(true, 2*time.Hour, true)
		replaceAmount("-1")
		checkRecovery(2*time.Hour, true)
		click("登录自启延迟单位")
		click("秒")
		replaceAmount("3000000")
		click("登录自启延迟单位")
		click("小时") // The same amount overflows in hours.
		checkRecovery(3000000*time.Second, true)
		replaceAmount("0")
		replaceAmount("")
		checkRecovery(0, true)

		// Reopen a saved, disabled trigger with the default delay.
		click("登录时自动启动")
		task.Config = check(false, 0, true)
		d.original, d.form = task, newTaskEditor(task.Name, task.Config)
		tt = ui.NewTester(content, 534, 320)
		check(false, 0, false)
		click("登录时自动启动")
		replaceAmount("")
		click("登录时自动启动")
		check(false, 0, false)
	}
}

func TestLogonDelayDrafts(t *testing.T) {
	task := exampleTasks()[0]
	task.Config.AutostartDelay = 30 * time.Second
	copyForm := newTaskEditor("", core.CopyConfig(task))
	copyForm.name = "新名称"
	importForm := newImportEditor(task.Name, task.Config)
	for i, e := range []*taskEditor{copyForm, importForm} {
		_, saved, err := e.result()
		if err != nil || saved.Autostart != (i == 1) || saved.AutostartDelay != 30*time.Second {
			t.Errorf("incorrect draft %d: %+v %v", i, saved, err)
		}
	}
}
