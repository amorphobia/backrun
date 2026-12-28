package core

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
)

func TestCopyConfig(t *testing.T) {
	task := scheduler.Task{
		Name: "source", State: "Running", HasLogon: true,
		Config: config.Config{
			Executable: `D:\Tools\worker.exe`, Autostart: true, AutostartDelay: 30 * time.Second,
			Arguments:   []string{"", "--port", "8000"},
			Environment: []config.EnvVar{{Name: "MODE", Value: "prod"}},
			Stdout:      `D:\Logs\worker.log`, Restart: "always",
		},
	}
	want := task.Config
	want.Autostart = false
	draft := CopyConfig(task)
	if !reflect.DeepEqual(draft, want) {
		t.Fatalf("unexpected draft: %+v", draft)
	}
	draft.Arguments[2] = "8001"
	draft.Environment[0].Value = "dev"
	if !task.Config.Autostart || task.Config.Arguments[2] != "8000" || task.Config.Environment[0].Value != "prod" {
		t.Fatal("editing the copy changed the original")
	}
}

// Exercise the GUI snapshot checks with inert registrations, including names
// that require the "--" separator in the scheduler action.
func TestCopyRenameScheduler(t *testing.T) {
	if os.Getenv("BACKRUN_TEST_SCHEDULER") != "1" {
		t.Skip("set BACKRUN_TEST_SCHEDULER=1 to test against Windows Task Scheduler")
	}
	name := "Backrun-copy-" + rand.Text()
	copyName, newName := "-"+name+" 副本", "-"+name+" 新名称"
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open("add", name)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cfg := config.Config{Executable: filepath.Join(t.TempDir(), "worker.exe"), Arguments: []string{"before"}}
	remove := func(n string) {
		if s.CheckAvailable(n) == nil {
			return
		}
		task, err := s.Get(n)
		if err != nil || task.Command != exe || task.Config.Executable != cfg.Executable || task.HasLogon || task.Active() {
			t.Errorf("unexpected registration for %q, refusing cleanup: %v", n, err)
			return
		}
		if err := s.RemoveUnchanged(task); err != nil {
			t.Errorf("cleaning up %q: %v", n, err)
		}
	}
	if err := s.Add(name, cfg); err != nil {
		t.Fatal(err)
	}
	defer remove(name)
	defer remove(copyName)
	defer remove(newName)
	read := func(n string) scheduler.Task {
		t.Helper()
		task, err := s.Get(n)
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	stale := read(name)
	cfg.Description = "updated"
	if err := s.SaveConfig(stale, cfg); err != nil {
		t.Fatal(err)
	}
	if err := s.CopyUnchanged(stale, copyName, CopyConfig(stale)); err == nil || !strings.Contains(err.Error(), "已被其他进程修改") {
		t.Fatalf("stale copy: %v", err)
	}
	if err := s.RenameUnchanged(stale, newName); err == nil || !strings.Contains(err.Error(), "已被其他进程修改") {
		t.Fatalf("stale rename: %v", err)
	}
	src := read(name)
	draft := CopyConfig(src)
	draft.Arguments[0] = "edited"
	if err := s.CopyUnchanged(src, copyName, draft); err != nil {
		t.Fatal(err)
	}
	copyTask := read(copyName)
	if !read(name).SameDefinition(src) || !reflect.DeepEqual(copyTask.Config, draft) {
		t.Fatal("copy did not preserve the source and the edited draft separately")
	}
	if err := s.RenameUnchanged(copyTask, newName); err != nil {
		t.Fatal(err)
	}
	copyTask.Name = newName
	if err := s.CheckAvailable(copyName); err != nil || !read(newName).SameDefinition(copyTask) {
		t.Fatalf("rename changed the configuration or retained the old name: %v", err)
	}
}
