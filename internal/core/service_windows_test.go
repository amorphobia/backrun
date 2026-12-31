package core

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/scheduler"
	"golang.org/x/sys/windows"
)

func TestStopInterruptsRetryMutex(t *testing.T) {
	name := retryLock(t.TempDir())
	release, err := acquire(name, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(stop)
	done := make(chan error, 1)
	go func() {
		release, err := acquireUntil(name, 3000, stop)
		if release != nil {
			release()
		}
		done <- err
	}()
	if err := windows.SetEvent(stop); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
		t.Fatalf("retry did not observe stop: %v", err)
	}
	// Even an immediately available mutex cannot override a pending stop.
	if unlock, err := acquireUntil(name, 0, stop); err != windows.ERROR_OPERATION_ABORTED {
		if unlock != nil {
			unlock()
		}
		t.Fatalf("retry won the stop race: %v", err)
	}
}

type fakeController struct {
	task  scheduler.Task
	fail  string
	calls []string
}

func (s *fakeController) Get(string) (scheduler.Task, error) {
	s.calls = append(s.calls, "get")
	if s.fail == "confirm" && s.task.State == "Ready" {
		return scheduler.Task{}, errors.New("get failed")
	}
	return s.task, nil
}

func (s *fakeController) stopTask(scheduler.Task) error {
	s.calls = append(s.calls, "stop")
	if s.fail == "stop" {
		return errors.New("stop failed")
	}
	s.task.State = "Ready"
	if s.fail == "edited" {
		s.task.Command = "new.exe"
	}
	if s.fail == "demand" {
		s.task.DemandStartDisabled = true
	}
	return nil
}

func (s *fakeController) Start(string) error {
	s.calls = append(s.calls, "start")
	if s.fail == "start" {
		return errors.New("start failed")
	}
	return nil
}

func TestReportConfirmedStop(t *testing.T) {
	for _, tc := range []struct{ command, initial, fail, want string }{
		{"stop", "Ready", "", "get"},
		{"stop", "Running", "", "get stop get report"},
		{"restart", "Ready", "", "get start"},
		{"restart", "Queued", "", "get stop get report start"},
		{"start", "Running", "", "get"},
		{"stop", "Running", "stop", "get stop"},
		{"restart", "Running", "confirm", "get stop get"},
		{"restart", "Running", "edited", "get stop get report"},
		{"restart", "Running", "start", "get stop get report start"},
	} {
		name := t.TempDir() // a unique name for the supervisor mutex
		s := &fakeController{task: scheduler.Task{Name: name, State: tc.initial}, fail: tc.fail}
		_, err := control(s, name, tc.command, nil, func(task string) {
			if task != name {
				t.Errorf("wrong task %q", task)
			}
			s.calls = append(s.calls, "report")
		})
		if got := strings.Join(s.calls, " "); got != tc.want || (err != nil) != (tc.fail != "") {
			t.Errorf("%+v: got %q, error %v", tc, got, err)
		}
	}
}

func TestDemandStartDisabled(t *testing.T) {
	msg := i18n.Text()
	for _, tc := range []struct{ command, state, wantCalls, wantErr string }{
		{"start", "Running", "get", ""},
		{"start", "Queued", "get", ""},
		{"start", "Ready", "get", msg.AppDemandStartDisabled},
		{"restart", "Ready", "get", msg.AppDemandStartDisabled},
		{"restart", "Running", "get", msg.AppDemandStartDisabled},
		{"restart", "Queued", "get", msg.AppDemandStartDisabled},
		{"stop", "Running", "get stop get report", ""},
	} {
		task := scheduler.Task{Name: t.TempDir(), State: tc.state, DemandStartDisabled: true}
		s := &fakeController{task: task}
		_, err := control(s, task.Name, tc.command, &task, func(string) { s.calls = append(s.calls, "report") })
		if calls := strings.Join(s.calls, " "); calls != tc.wantCalls || (err != nil) != (tc.wantErr != "") ||
			err != nil && err.Error() != tc.wantErr {
			t.Errorf("%s %s: calls %q, error %v", tc.command, tc.state, calls, err)
		}
	}
}

func TestDemandStartDisabledWhileStopping(t *testing.T) {
	task := scheduler.Task{Name: t.TempDir(), State: "Running"}
	s := &fakeController{task: task, fail: "demand"}
	_, err := control(s, task.Name, "restart", nil, func(string) { s.calls = append(s.calls, "report") })
	if strings.Join(s.calls, " ") != "get stop get report" || err == nil ||
		!strings.Contains(err.Error(), "原实例已停止") || !strings.Contains(err.Error(), i18n.Text().AppDemandStartDisabled) {
		t.Fatalf("restart after disabling demand start: calls %v, error %v", s.calls, err)
	}
}

func TestEditedTask(t *testing.T) {
	for _, tc := range []struct {
		hadTrigger, wasEnabled, enable, wantTrigger bool
	}{
		{false, false, false, false},
		{false, false, true, true},
		{true, false, false, true},
		{true, false, true, true},
		{true, true, false, false},
		{true, true, true, true},
	} {
		old := scheduler.Task{
			Name: "Demo", Command: "D:\\tools\\backrun.exe", State: "Running",
			HasLogon: tc.hadTrigger, DemandStartDisabled: true, Config: config.Config{Autostart: tc.wasEnabled, Description: "旧说明"},
		}
		cfg := config.Config{
			Executable: "D:\\apps\\worker.exe", Arguments: []string{"", "a b"}, Autostart: tc.enable,
			Environment: []config.EnvVar{{Name: "MODE", Value: "test"}},
		}
		want := old
		want.Config, want.HasLogon = cfg, tc.wantTrigger
		if got := editedTask(old, cfg); !reflect.DeepEqual(got, want) {
			t.Errorf("edit %+v: got %+v, want %+v", tc, got, want)
		}
	}
}

func TestEditedTaskKeepsDisabledDelay(t *testing.T) {
	original := scheduler.Task{Name: "Demo", State: "Ready"}
	cfg := original.Config
	cfg.AutostartDelay = time.Minute
	saved := editedTask(original, cfg)
	if !saved.HasLogon || saved.Config.Autostart {
		t.Fatal("a preconfigured delay needs a disabled trigger")
	}
	cfg.Autostart = true
	start := editedTask(saved, cfg)
	if !start.HasLogon || !start.Config.Autostart || start.Config.AutostartDelay != time.Minute {
		t.Fatal("lost the delay when enabling autostart")
	}
	cfg.Autostart = false
	off := editedTask(start, cfg)
	if !off.SameDefinition(saved) {
		t.Fatal("turning off autostart dropped the trigger")
	}
	cfg.AutostartDelay = 0
	if !editedTask(off, cfg).SameDefinition(original) {
		t.Fatal("clearing a disabled delay left a trigger behind")
	}
}

func TestSaveConfigValidatesBeforeWrite(t *testing.T) {
	s := &Service{Store: new(scheduler.Store)}
	old := scheduler.Task{Name: "Demo", Config: config.Config{Executable: "D:\\apps\\worker.exe"}}
	invalid := old.Config
	invalid.RestartDelay = "-1s"
	err := s.SaveConfig(old, invalid)
	if err == nil || !strings.Contains(err.Error(), "restart-delay") {
		t.Fatalf("invalid edit: %v", err)
	}
}

func TestRepairOnlyMissing(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "new.exe")
	old := filepath.Join(dir, "old.exe")
	for _, p := range []string{old, exe} {
		if err := os.WriteFile(p, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	self, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	task := scheduler.Task{Name: "测试", Command: old, Config: config.Config{Arguments: []string{"", "a b"}, Stdout: "out"}}
	fail := errors.New("write failed")
	var writes int
	update := func(before, after scheduler.Task) error {
		writes++
		expected := task
		expected.Command = exe
		if !reflect.DeepEqual(before, task) || !reflect.DeepEqual(after, expected) {
			t.Fatal("repair changed unrelated fields")
		}
		return fail
	}
	if _, err := repair(task, exe, self, false, update); err != nil || writes != 0 {
		t.Fatal("changed a valid copy")
	}
	if msg, err := repair(task, exe, self, false, nil); err != nil || !strings.Contains(msg, "保留已有副本") {
		t.Fatalf("valid copy preview: %q, %v", msg, err)
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	if msg, err := repair(task, exe, self, false, nil); err != nil || !strings.Contains(msg, "修复") ||
		!strings.Contains(msg, old) || !strings.Contains(msg, exe) {
		t.Fatalf("missing path preview: %q, %v", msg, err)
	}
	if _, err := repair(task, exe, self, false, update); !errors.Is(err, fail) || writes != 1 {
		t.Fatal("update error lost")
	}
	task.Command = exe
	if _, err := repair(task, exe, self, false, update); err != nil || writes != 1 {
		t.Fatal("not idempotent")
	}
	task.Command = "invalid\x00path"
	if _, err := repair(task, exe, self, false, update); err == nil || writes != 1 {
		t.Fatal("treated a failed path lookup as a missing file")
	}
}

func TestRepairRebind(t *testing.T) {
	dir := t.TempDir()
	exe, old := filepath.Join(dir, "new.exe"), filepath.Join(dir, "old.exe")
	for _, path := range []string{exe, old} {
		if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	self, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	task := scheduler.Task{Name: "Demo", Command: old, HasLogon: true, Config: config.Config{
		Description: "原说明", Autostart: true, Arguments: []string{"private-arg", ""},
		Environment: []config.EnvVar{{Name: "MODE", Value: "private-value"}},
	}}
	var writes int
	update := func(before, after scheduler.Task) error {
		writes++
		want := task
		want.Command = exe
		if !reflect.DeepEqual(before, task) || !reflect.DeepEqual(after, want) {
			t.Fatal("rebind changed unrelated fields")
		}
		return nil
	}
	states := []string{"Ready", "Disabled", "Running", "Queued", "Unknown", ""}
	for i, state := range states {
		task.State = state
		msg, err := repair(task, exe, self, true, nil)
		if err != nil || !strings.Contains(msg, old) || !strings.Contains(msg, exe) ||
			!strings.Contains(msg, "重新绑定") || strings.Contains(msg, "private") || writes != i {
			t.Fatalf("rebind preview: %q, %v", msg, err)
		}
		if msg, err := repair(task, exe, self, true, update); err != nil || strings.Contains(msg, "private") || writes != i+1 {
			t.Fatalf("rebind %q: %q, %v", state, msg, err)
		}
	}
	task.Command = exe
	if _, err := repair(task, exe, self, true, update); err != nil || writes != len(states) {
		t.Fatal("rebind changed an already bound task")
	}
	for _, dryRun := range []bool{true, false} {
		if _, _, err := new(Service).Repair("", dryRun, true); err == nil {
			t.Fatal("accepted global rebind")
		}
	}
}

func TestSupervisorAction(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.exe")
	if err := os.WriteFile(other, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, want string
		invalid    bool
	}{
		{exe, "", false},
		{other, "rebind", false},
		{filepath.Join(dir, "missing.exe"), "repair", false},
		{dir, "repair", false},
		{"relative.exe", "", true},
		{filepath.Join(dir, "invalid\x00name"), "", true},
		{`\\.\pipe\backrun`, "", true},
	} {
		task := scheduler.Task{Command: tc.path, State: "Running"}
		got, err := SupervisorAction(task)
		if got != tc.want || (err != nil) != tc.invalid {
			t.Errorf("%q: got %q, %v", tc.path, got, err)
		}
	}
}

func TestRepairTaskRejectsStaleAction(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old.exe")
	task := scheduler.Task{Name: "Demo", Command: old, State: "Running"}
	// No scheduler connection. Stale actions must fail before any write.
	s := new(Service)
	for _, action := range []string{"rebind", "", "other"} {
		if err := s.RepairTask(task, action); err == nil {
			t.Fatalf("accepted %q on a missing file", action)
		}
	}
	if err := os.WriteFile(old, []byte("recovered"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.RepairTask(task, "repair"); err == nil {
		t.Fatal("a recovered path must not be rebound")
	}
}

func TestRepairRebindLink(t *testing.T) {
	dir := t.TempDir()
	exe, link := filepath.Join(dir, "current.exe"), filepath.Join(dir, "alias.exe")
	if err := os.WriteFile(exe, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(exe, link); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	self, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	task := scheduler.Task{Name: "demo", State: "Ready", Command: link}
	for _, rebind := range []bool{false, true} {
		if _, change, err := repairAction(task, exe, self, rebind); err != nil || change != rebind {
			t.Fatalf("same file with rebind=%t: change=%t, err=%v", rebind, change, err)
		}
	}
}

func TestExclusiveOperation(t *testing.T) {
	name := "test:" + t.TempDir()
	release, err := acquire(name, 0)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error)
	go func() {
		unlock, err := acquire(name, 0)
		if err == nil {
			unlock()
		}
		result <- err
	}()
	other := <-result
	release()
	if other == nil {
		t.Fatal("another thread acquired the same lock")
	}
	again, err := acquire(name, 0)
	if err != nil {
		t.Fatal(err)
	}
	again()
}
