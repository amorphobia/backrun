package scheduler

import (
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"golang.org/x/sys/windows"
)

func TestSameDefinitionForEdit(t *testing.T) {
	original := Task{Name: "Demo", Command: "D:\\tools\\backrun.exe", State: "Ready"}
	current := original
	current.State, current.instances = "Running", 1
	current.LastRun, current.LastResult = "2026-12-27 12:00:00", new(uint32)
	current.Config.Arguments, current.Config.Environment = []string{}, []config.EnvVar{}
	if !original.SameDefinition(current) {
		t.Fatal("running state, history or empty XML lists invalidated the snapshot")
	}
	for field, change := range map[string]func(*Task){
		"name":        func(t *Task) { t.Name = "demo" },
		"supervisor":  func(t *Task) { t.Command = "D:\\other\\backrun.exe" },
		"trigger":     func(t *Task) { t.HasLogon = true },
		"autostart":   func(t *Task) { t.Config.Autostart = true },
		"description": func(t *Task) { t.Config.Description = "new" },
		"arguments":   func(t *Task) { t.Config.Arguments = []string{""} },
		"environment": func(t *Task) { t.Config.Environment = []config.EnvVar{{Name: "MODE"}} },
		"log":         func(t *Task) { t.Config.LogRotateKeep = "2" },
	} {
		changed := current
		change(&changed)
		if original.SameDefinition(changed) {
			t.Errorf("missed concurrent change to %s", field)
		}
	}
	original.Config.LogRotateInterval, current.Config.LogRotateInterval = "1d", "daily"
	if !original.SameDefinition(current) {
		t.Fatal("canonical interval from XML failed read-back comparison")
	}
}

func TestRequireStopped(t *testing.T) {
	for _, state := range []string{"Ready", "Disabled", "Running", "Queued", "Unknown", ""} {
		for _, instances := range []int32{0, 1} {
			task := Task{State: state, instances: instances}
			allowed := instances == 0 && (state == "Ready" || state == "Disabled")
			if (task.RequireStopped() == nil) != allowed {
				t.Errorf("state %q, instances %d: allowed should be %t", state, instances, allowed)
			}
		}
	}
}

func TestCheckAvailableWithoutFolder(t *testing.T) {
	s := new(Store)
	if err := s.CheckAvailable("demo"); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckAvailable("invalid/name"); err == nil {
		t.Fatal("preview accepted invalid name")
	}
}

func TestTaskHistory(t *testing.T) {
	const notRun = int32(windows.SCHED_S_TASK_HAS_NOT_RUN)
	for _, tm := range []time.Time{{}, time.Date(1999, 11, 30, 0, 0, 0, 0, time.Local)} {
		if last, code := taskHistory(tm, notRun, true); last != "" || code != nil {
			t.Fatalf("unexpected history for a new task: %q, %v", last, code)
		}
	}
	tm := time.Date(2026, 12, 25, 9, 30, 0, 0, time.Local)
	for _, result := range []int32{0, notRun, -1} {
		last, code := taskHistory(tm, result, true)
		if last != "2026-12-25 09:30:00" || code == nil || *code != uint32(result) {
			t.Fatalf("lost real history for exit code %d: %q, %v", result, last, code)
		}
	}
	if last, code := taskHistory(tm, 0, false); last == "" || code != nil {
		t.Errorf("missing result changed run time or became success: %q, %v", last, code)
	}
}
