package desktop

import (
	"reflect"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/egoist/mygo/ui"
)

func TestRestartPreview(t *testing.T) {
	for _, tc := range []struct {
		cfg  config.Config
		want string
	}{
		{config.Config{}, "不自动重启"},
		{config.Config{Restart: "always", RestartDelay: "500ms"}, "固定 500ms"},
		{config.Config{Restart: "always", RestartLimit: "3"}, "固定 5s，最多连续重启 3 次"},
		{config.Config{Restart: "on-failure", RestartMaxDelay: "1m"}, "5s → 10s → 20s → 40s → 1m → …"},
		{config.Config{Restart: "always", RestartLimit: "1", RestartMaxDelay: "2m"}, "5s"},
		{config.Config{Restart: "always", RestartLimit: "3", RestartMaxDelay: "7s"}, "5s → 7s → 7s"},
		{config.Config{Restart: "always", RestartLimit: "999999", RestartMaxDelay: "1h"}, "5s → 10s → 20s → 40s → 1m20s → …"},
	} {
		if preview := retryPreview(tc.cfg); preview != tc.want {
			t.Errorf("preview %q, want %q", preview, tc.want)
		}
	}
}

func TestRestartEditorControls(t *testing.T) {
	for _, modern := range []bool{true, false} {
		original := config.Config{Executable: `D:\demo.exe`, Arguments: []string{"--demo"}, Restart: "on-failure"}
		e := newTaskEditor("测试", original)
		e.page = pageRestart
		tt := ui.NewTester(func(c *ui.Context) {
			applyTheme(c, modern)
			ui.Column(c).Fill().Children(func() { e.view(c, nil) })
		}, 506, 408)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("click %s: %v; labels %q", label, err, tt.Texts())
			}
		}
		set := func(label, value string) {
			t.Helper()
			click(label)
			tt.Key(ui.Ctrl, ui.KeyA)
			tt.Type(value)
		}
		if !tt.HasText("固定 5s") || e.dirty() {
			t.Fatal("initial preview", tt.Texts())
		}
		click("指数退避")
		click("限制连续重启次数")
		if !e.dirty() || !tt.HasText("5s → 10s → 20s → 40s → 1m") {
			t.Fatal("missing preview", tt.Texts())
		}
		set("最大延迟输入框", "2s")
		if _, _, err := e.result(); err == nil || e.page != pageRestart {
			t.Fatal("accepted a maximum below the initial delay")
		}
		set("最大延迟输入框", "7s")
		set("重启上限输入框", "0")
		if _, _, err := e.result(); err == nil {
			t.Fatal("accepted zero with limit enabled")
		}
		set("重启上限输入框", "3")
		if !tt.HasText("5s → 7s → 7s") {
			t.Fatal("custom preview", tt.Texts())
		}
		click("限制连续重启次数")
		click("指数退避")
		if _, saved, err := e.result(); err != nil || e.dirty() || !reflect.DeepEqual(saved, original) {
			t.Fatalf("toggling back changed the original settings: %+v, %v", saved, err)
		}
		click("指数退避")
		click("限制连续重启次数")
		set("稳定运行时间", "3m")
		_, cfg, err := e.result()
		if err != nil || cfg.RestartDelay != "" || cfg.RestartMaxDelay != "7s" || cfg.RestartLimit != "3" || cfg.RestartResetAfter != "3m" {
			t.Fatalf("lost retry settings: %+v, %v", cfg, err)
		}
		if s := restartSummary(cfg); s != "失败时，指数退避 5s 至 7s，连续上限 3 次，稳定运行 3m 后重置" {
			t.Fatal(s)
		}
	}
}
