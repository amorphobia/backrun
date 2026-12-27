package core

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
)

// TestSaveConfigScheduler registers one inert task. Each operation opens a
// fresh COM connection, as when editing in the GUI while the CLI is in use.
func TestSaveConfigScheduler(t *testing.T) {
	if os.Getenv("BACKRUN_TEST_SCHEDULER") != "1" {
		t.Skip("set BACKRUN_TEST_SCHEDULER=1 to test against Windows Task Scheduler")
	}
	name := "Backrun-save-" + rand.Text()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "测试 & 工具")
	before := config.Config{Executable: filepath.Join(dir, "before.exe")}
	want := config.Config{
		Description: "GUI 保存", Executable: filepath.Join(dir, "worker A.exe"), WorkingDirectory: dir,
		Arguments: []string{"", "  前后  ", "a\"b", "a b\\", "行一\n行二\r\n", "\t", ""},
		Environment: []config.EnvVar{
			{Name: "EMPTY"}, {Name: "MODE", Value: "  中文 & <值>  "},
			{Name: "PATH", Value: dir + ";%PATH%", Expand: true}, {Name: "HIDDEN", Unset: true},
		},
		Stdin: filepath.Join(dir, "in.txt"), Stdout: filepath.Join(dir, "out.txt"), Stderr: filepath.Join(dir, "err.txt"),
		Restart: "on-failure", RestartDelay: "2500ms",
	}
	withService := func(operation string, run func(*Service)) {
		t.Helper()
		s, err := Open(operation, name)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		run(s)
	}
	read := func(s *Service) scheduler.Task {
		t.Helper()
		task, err := s.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		if task.Name != name || task.Command != exe || task.HasLogon || task.Active() ||
			(task.Config.Executable != before.Executable && task.Config.Executable != want.Executable) {
			t.Fatalf("unexpected registration for %q, refusing to modify it", name)
		}
		return task
	}
	withService("add", func(s *Service) {
		if err := s.Add(name, before); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			withService("remove", func(s *Service) {
				read(s)
				if err := s.Remove(name); err != nil {
					t.Errorf("remove test task %q: %v", name, err)
				}
			})
		})
	})
	var snapshot scheduler.Task
	withService("info", func(s *Service) { snapshot = read(s) })
	withService("edit", func(s *Service) {
		if err := s.SaveConfig(snapshot, want); err != nil {
			t.Fatal(err)
		}
	})
	withService("info", func(s *Service) {
		snapshot = read(s)
		if !reflect.DeepEqual(snapshot.Config, want) {
			t.Fatal("saved configuration did not round-trip")
		}
	})

	description := "CLI 修改"
	withService("set", func(s *Service) {
		if err := s.Configure(name, "description", &description); err != nil {
			t.Fatal(err)
		}
	})
	withService("edit", func(s *Service) {
		stale := snapshot.Config
		stale.Restart = "never"
		if err := s.SaveConfig(snapshot, stale); err == nil || !strings.Contains(err.Error(), "已被其他进程修改") {
			t.Fatalf("expected a stale edit conflict, got %v", err)
		}
		if err := s.RemoveUnchanged(snapshot); err == nil || !strings.Contains(err.Error(), "已被其他进程修改") {
			t.Fatalf("expected a stale delete conflict, got %v", err)
		}
		if _, err := s.ControlUnchanged(snapshot, "stop"); err == nil || !strings.Contains(err.Error(), "已被其他进程修改") {
			t.Fatalf("expected a stale control conflict, got %v", err)
		}
	})
	withService("info", func(s *Service) {
		want.Description = description
		if !reflect.DeepEqual(read(s).Config, want) {
			t.Fatal("stale edit overwrote a CLI change")
		}
	})
}
