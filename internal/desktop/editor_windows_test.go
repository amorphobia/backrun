package desktop

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/egoist/mygo/ui"
)

func TestTaskEditorSnapshot(t *testing.T) {
	cfg := config.Config{
		Executable: "D:/My Apps/example.exe", WorkingDirectory: "D:\\Jobs\\", Autostart: true,
		Arguments:   []string{"", "a b", "first\r\nsecond", "a\"b", "end\\"},
		Description: "第一行\r\n第二行", Restart: "on-failure", RestartDelay: "5000ms",
		RestartMaxDelay: "1m", RestartLimit: "5", RestartResetAfter: "2m",
		StopMethod: "wm-close", StopTimeout: "1m30s",
		Stdin: "D:/in", Stdout: "D:\\out", Stderr: "D:\\out",
		LogTimestamp: "both", LogRotate: "online", LogRotateSize: "8192kib", LogRotateInterval: "weekly", LogRotateKeep: "07",
		Environment: []config.EnvVar{
			{Name: "MASK", Unset: true}, {Name: "EMPTY"},
			{Name: "PATH", Expand: true, Value: "D:\\Bin;%PATH%"},
			{Name: "MULTI", Value: "1\r\n2"},
		},
	}
	e := newTaskEditor("任务", cfg)
	if !e.fixedName || e.dirty() {
		t.Fatal("initial edit must lock the name and keep the draft clean")
	}
	name, saved, err := e.result()
	if err != nil || name != "任务" || !reflect.DeepEqual(saved, cfg) {
		t.Fatalf("name %q, config %+v, error %v", name, saved, err)
	}
	saved.Arguments[0] = "mutated"
	saved.Environment[0].Name = "mutated"
	e.rules[2].action = "unset"
	if !e.dirty() || cfg.Arguments[0] != "" || cfg.Environment[0].Name != "MASK" {
		t.Fatal("editing or saving changed the original snapshot")
	}
	_, modified, err := e.result()
	if err != nil || modified.Environment[2] != (config.EnvVar{Name: "PATH", Unset: true}) {
		t.Fatalf("mask retained a value or expand flag, err %v", err)
	}
	e.rules[2].action = "expand"
	if e.dirty() {
		t.Fatal("switching back should restore the existing rule")
	}
	imported := newImportEditor("任务", cfg)
	if imported.fixedName || imported.dirty() {
		t.Fatal("a fresh import must allow renaming and start clean")
	}
	imported.name = "新任务"
	if n, c, err := imported.result(); !imported.dirty() || n != "新任务" || err != nil || !reflect.DeepEqual(c, cfg) {
		t.Errorf("import changed config or prevented rename, name %q, err %v", n, err)
	}
}

func TestTaskEditorCreateAndValidate(t *testing.T) {
	e := newTaskEditor("", config.Config{})
	e.name, e.draft.Executable = "任务", "app.exe"
	e.draft.WorkingDirectory, e.draft.Stdout, e.draft.Stdin = "data", "out.log", "nul"
	e.draft.RestartDelay = "500ms"
	_, got, err := e.result()
	if err != nil || got.Stdin != "" || got.Policy() != "never" || got.RestartDelay != "500ms" {
		t.Fatalf("new config %+v, err %v", got, err)
	}
	for value, relative := range map[string]string{got.Executable: "app.exe", got.WorkingDirectory: "data", got.Stdout: "out.log"} {
		if want, err := filepath.Abs(relative); err != nil || value != want {
			t.Errorf("got %q, want %q, err %v", value, want, err)
		}
	}
	for _, tc := range []struct {
		name string
		page int
		edit func(*taskEditor)
	}{
		{"name", pageBasic, func(e *taskEditor) { e.name = " bad" }},
		{"exe", pageBasic, func(e *taskEditor) { e.draft.Executable = "" }},
		{"delay", pageRestart, func(e *taskEditor) { e.draft.RestartDelay = "0s" }},
		{"maxDelay", pageRestart, func(e *taskEditor) { e.draft.RestartMaxDelay = "100ms" }},
		{"resetAfter", pageRestart, func(e *taskEditor) { e.draft.RestartResetAfter = "-1m" }},
		{"stream", pageStreams, func(e *taskEditor) { e.draft.Stdout = "out*" }},
		{"duplicate", pageEnvironment, func(e *taskEditor) {
			e.rules = []*editorRule{{name: "Path", value: "private"}, {name: "PATH", action: "unset"}}
		}},
		{"nameEquals", pageEnvironment, func(e *taskEditor) { e.rules = []*editorRule{{name: "X=Y", value: "private"}} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := newImportEditor("任务", got)
			ed.page = (tc.page + 1) % 4
			tc.edit(ed)
			if _, _, err := ed.result(); err == nil || strings.Contains(err.Error(), "private") || ed.page != tc.page {
				t.Fatalf("page %d, err %v", ed.page, err)
			}
		})
	}
}

func TestTaskEditorControls(t *testing.T) {
	for _, modern := range []bool{false, true} {
		e := newTaskEditor("测试", config.Config{
			Executable: "D:\\app.exe", Arguments: []string{"--name", "A B"},
			Environment: []config.EnvVar{{Name: "TEST", Value: "hidden-value"}},
		})
		tt := ui.NewTester(func(c *ui.Context) {
			applyTheme(c, modern)
			ui.Column(c).Fill().Children(func() { e.view(c, nil) })
		}, 606, 458)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("click %s, modern %t: %v; labels %q", label, modern, err, tt.Texts())
			}
		}
		click("登录时自动启动")
		click("重启与停止")
		click("失败时")
		click("标准流")
		if !tt.HasText("标准输出") {
			t.Fatal("missing streams")
		}
		click("环境变量")
		if _, visible := tt.Find("变量值"); tt.HasText("hidden-value") || visible {
			t.Fatal("value visible by default")
		}
		click("显示值")
		if _, visible := tt.Find("变量值"); !e.rules[0].reveal || !visible {
			t.Fatalf("did not reveal value, labels %q", tt.Texts())
		}
		click("删除")
		click("添加变量")
		click("变量名")
		tt.Type("MODE")
		click("变量值")
		tt.Type("manual")
		click("基本设置")
		_, got, err := e.result()
		if err != nil || !got.Autostart || got.Restart != "on-failure" ||
			!slices.Equal(got.Environment, []config.EnvVar{{Name: "MODE", Value: "manual"}}) {
			t.Fatalf("saved config %+v, err %v", got, err)
		}
	}
}
