package core

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
)

func TestCheckAllEmpty(t *testing.T) {
	r := CheckAll(nil, 2)
	b, err := json.Marshal(r)
	if err != nil || !bytes.Contains(b, []byte(`"tasks":[]`)) || r.Skipped != 2 ||
		!strings.Contains(r.Summary(), "共 0 个任务") || !strings.Contains(r.Summary(), "跳过 2") {
		t.Fatalf("empty report: %s (%v), %s", b, err, r.Summary())
	}
}

func TestCheckAllCountsTasks(t *testing.T) {
	ok := taskForCheck(t)
	warn, broken, pending := ok, ok, ok
	warn.Name, warn.State = "已禁用", "Disabled"
	broken.Name, broken.State = "路径错误", "Running"
	dir := t.TempDir()
	broken.Config.Executable = filepath.Join(dir, "absent.exe")
	broken.Config.Stdin = filepath.Join(dir, "absent.in")
	broken.Config.Stderr = `\\.\pipe\skip`
	pending.Name, pending.State = "运行中", "Running"

	r := checkAll([]scheduler.Task{ok, warn, broken, pending}, 0, func(task scheduler.Task) *instance.Details {
		if !task.Active() {
			t.Fatalf("looked for a supervisor on a stopped task: %s", task.Name)
		}
		return &instance.Details{
			ConfigState: instance.ConfigPending, ChangedKeys: []string{"arguments", "env"},
			VersionState: instance.VersionDifferent,
		}
	})
	if len(r.Tasks) != 4 || r.Errors != 1 || r.Warnings != 1 || r.Notices != 1 || r.Skipped != 0 {
		t.Fatalf("counted findings instead of tasks: %s", r.Summary())
	}
	for i, level := range []string{"ok", "warning", "error", "notice"} {
		item := r.Tasks[i]
		if item.Level != level || item.LevelText() == "未知" || (item.Runtime == nil) != (i < 2) {
			t.Fatalf("task %d: %+v", i, item)
		}
		for _, check := range item.Checks {
			if check.Label() == "" || check.LevelText() == "未知" {
				t.Errorf("missing display label for %+v", check)
			}
		}
	}
	if r.Tasks[0].Summary() != "" || len(r.Tasks[0].Checks) != 7 || r.Tasks[1].Warnings != 1 {
		t.Fatal("unexpected baseline or warning-only report")
	}
	item := r.Tasks[2]
	if item.Name != broken.Name || item.Errors != 2 || item.Warnings != 1 || item.Runtime.ConfigState != "pending" ||
		item.Runtime.VersionState != "different" || strings.Join(item.Runtime.ChangedKeys, ",") != "arguments,env" {
		t.Fatalf("mixed issues: %+v", item)
	}
	s := item.Summary()
	for _, want := range []string{"目标程序", "标准输入", "标准错误", "待重启（启动参数、环境变量）", "监管器版本"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %q", want, s)
		}
	}
	if !strings.HasPrefix(s, "目标程序") || strings.Contains(s, dir) {
		t.Errorf("expected concise severity-ordered summary: %q", s)
	}
	b, err := json.Marshal(r)
	if err != nil || bytes.Contains(b, []byte("hidden-")) || bytes.Contains(b, []byte("MODE")) {
		t.Fatal("invalid JSON or private data in report")
	}
}

func TestCheckAllRuntime(t *testing.T) {
	task := taskForCheck(t)
	task.State = "Running"
	for _, tc := range []struct {
		name     string
		live     *instance.Details
		wantKeys string
	}{
		{"no snapshot", nil, "runtime"},
		{"applied", &instance.Details{ConfigState: instance.ConfigApplied, VersionState: instance.VersionSame, ChangedKeys: []string{}}, ""},
		{"unknown", &instance.Details{ConfigState: instance.ConfigUnknown, VersionState: instance.VersionUnknown}, "config,version"},
		{"different build", &instance.Details{ConfigState: instance.ConfigApplied, VersionState: instance.VersionDifferent}, "version"},
		{"pending only", &instance.Details{ConfigState: instance.ConfigPending, VersionState: instance.VersionSame, ChangedKeys: []string{"env"}}, "config"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := checkAll([]scheduler.Task{task}, 0, func(scheduler.Task) *instance.Details { return tc.live })
			got := r.Tasks[0]
			var keys []string
			for _, item := range got.Checks {
				if item.Level == "notice" {
					keys = append(keys, item.Key)
				}
			}
			if strings.Join(keys, ",") != tc.wantKeys || (got.Runtime == nil) != (tc.live == nil) ||
				r.Errors != 0 || r.Warnings != 0 || (got.Level == "ok") != (tc.wantKeys == "") {
				t.Fatalf("unexpected runtime findings: %+v", got)
			}
		})
	}
}

func TestRefreshCheckRuntime(t *testing.T) {
	task := taskForCheck(t)
	task.State = "Running"
	r := checkAll([]scheduler.Task{task}, 0, func(scheduler.Task) *instance.Details {
		return &instance.Details{ConfigState: instance.ConfigPending, ChangedKeys: []string{"env"}, VersionState: instance.VersionDifferent}
	})
	before := r.Tasks[0]
	missing := before.WithRuntime(nil)
	if missing.Level != "notice" || missing.Runtime != nil || len(missing.Checks) != 8 || missing.Checks[7].Key != "runtime" {
		t.Fatal("stale comparisons after a supervisor disappeared")
	}
	if before.Checks[7].Key != "config" || !strings.Contains(before.Summary(), "环境变量") {
		t.Fatal("changing the view mutated the original report")
	}
	applied := &instance.Details{ConfigState: instance.ConfigApplied, ChangedKeys: []string{}, VersionState: instance.VersionSame}
	after := missing.WithRuntime(applied)
	if after.Level != "ok" || after.Summary() != "" || len(after.Checks) != 7 || after.Runtime.ConfigState != "applied" {
		t.Fatal("notices remained after the configuration was applied")
	}
	before.Level, before.Errors = "error", 1
	if before.WithRuntime(applied).Level != "error" {
		t.Fatal("runtime refresh cleared a file error")
	}
}
