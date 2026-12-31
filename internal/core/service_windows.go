// Package core coordinates operations shared by the CLI and GUI.
package core

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/supervisor"
	"golang.org/x/sys/windows"
)

type Service struct {
	*scheduler.Store
	unlock       func()
	resume       func()
	escalateOnly bool
}

// Serialize registration changes across processes. A per-task guard covers
// stop-wait-start without locking unrelated tasks during graceful shutdown.
func Open(command, name string) (*Service, error) {
	return open(command, name, command == "add")
}

func open(command, name string, createFolder bool) (*Service, error) {
	s := new(Service)
	var err error
	// Always take the per-task guard first. It also prevents a scheduled
	// retry from racing the controller while it connects to Task Scheduler.
	switch command {
	case "start", "stop", "restart", "force-stop":
		timeout := uint32(15000)
		if command == "force-stop" {
			timeout = 100
		}
		s.resume, err = acquire(retryLock(name), timeout)
		if command == "force-stop" && errors.Is(err, errBusy) {
			// Only signal the instance that is already stopping.
			s.escalateOnly = true
		} else if err != nil {
			return nil, err
		}
	}
	switch command {
	case "list", "get", "status", "info", "export", "check", "log", "repair-preview":
	default:
		if !s.escalateOnly {
			s.unlock, err = acquire("manage", 20000)
			if err != nil {
				s.Close()
				return nil, err
			}
		}
	}
	s.Store, err = scheduler.Open(createFolder)
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Service) Close() {
	if s.Store != nil {
		s.Store.Close()
	}
	if s.unlock != nil {
		s.unlock()
	}
	if s.resume != nil {
		s.resume()
	}
}

func retryLock(name string) string { return "retry:" + strings.ToUpper(name) }

func newTask(name string, c config.Config) (scheduler.Task, error) {
	exe, err := os.Executable()
	if err != nil {
		return scheduler.Task{}, err
	}
	return scheduler.Task{Name: name, Command: exe, Config: c, HasLogon: c.NeedsLogonTrigger()}, nil
}

func (s *Service) Add(name string, c config.Config) error {
	task, err := newTask(name, c)
	if err != nil {
		return err
	}
	return s.Create(task)
}

// SaveConfig uses the snapshot from when the editor opened. Store.Update
// compares it with the current registration before writing the whole edit.
func (s *Service) SaveConfig(original scheduler.Task, cfg config.Config) error {
	return s.Update(original, editedTask(original, cfg))
}

func editedTask(original scheduler.Task, cfg config.Config) scheduler.Task {
	next := original
	next.Config = cfg
	// A disabled logon trigger and no trigger both mean Autostart=false.
	// Preserve the distinction when changing unrelated fields.
	if original.Config.Autostart != cfg.Autostart || original.Config.AutostartDelay != cfg.AutostartDelay {
		next.HasLogon = cfg.NeedsLogonTrigger()
	}
	return next
}

func (s *Service) Configure(name, key string, value *string) error {
	old, err := s.Get(name)
	if err != nil {
		return err
	}
	next := old
	next.Config, err = old.Config.With(key, value)
	if err != nil {
		return err
	}
	if key == "autostart" || key == "autostart-delay" {
		next.HasLogon = next.Config.NeedsLogonTrigger()
	}
	return s.Update(old, next)
}

// ConfigureArguments replaces the saved list without parsing a command line.
func (s *Service) ConfigureArguments(name string, args []string) error {
	old, err := s.Get(name)
	if err != nil {
		return err
	}
	cfg := old.Config
	cfg.Arguments = args
	return s.SaveConfig(old, cfg)
}

// ConfigureEnv edits the saved rules only. Resetting a rule restores
// inheritance, while an Unset rule hides the variable from the target.
func (s *Service) ConfigureEnv(name string, rule config.EnvVar, reset bool) error {
	old, err := s.Get(name)
	if err != nil {
		return err
	}
	next := old
	if reset {
		next.Config = old.Config.ResetEnv(rule.Name)
	} else {
		next.Config = old.Config.WithEnv(rule)
	}
	return s.Update(old, next)
}

// Run is invoked by Task Scheduler. Release all COM resources before waiting
// on a process tree, and use a single config snapshot for every restart.
func Run(name string) uint32 {
	s, err := scheduler.Open(false)
	if err != nil {
		return supervisor.ConfigError(name, err)
	}
	t, err := s.Get(name)
	s.Close()
	if err != nil {
		return supervisor.ConfigError(name, err)
	}
	if !t.Active() {
		return supervisor.ConfigError(name, errors.New(i18n.Text().AppNoInstance))
	}
	self, err := os.Executable()
	if err != nil {
		return supervisor.ConfigError(name, err)
	}
	if self != t.Command {
		a, e1 := os.Stat(self)
		b, e2 := os.Stat(t.Command)
		if e1 != nil || e2 != nil || !os.SameFile(a, b) {
			return supervisor.ConfigError(name, errors.New(i18n.Text().AppSupervisorPathMismatch))
		}
	}
	release, err := acquire("run:"+t.Name, 0)
	if err != nil {
		return supervisor.ConfigError(name, err)
	}
	defer release()
	return supervisor.Run(t.Name, t.Config, func(stop windows.Handle) (func(), error) {
		return acquireUntil(retryLock(t.Name), 30000, stop)
	})
}

func (s *Service) Control(name, command string) (string, error) {
	return s.controlTask(name, command, nil, false)
}

// ControlUnchanged acts on the registration shown to the user. A task with
// the same name may now point at a different program.
func (s *Service) ControlUnchanged(original scheduler.Task, command string) (string, error) {
	return s.controlTask(original.Name, command, &original, false)
}

func (s *Service) ControlForce(name, command string) (string, error) {
	return s.controlTask(name, command, nil, true)
}

func (s *Service) ControlForceUnchanged(original scheduler.Task, command string) (string, error) {
	return s.controlTask(original.Name, command, &original, true)
}

func (s *Service) controlTask(name, command string, expected *scheduler.Task, force bool) (string, error) {
	if s.escalateOnly {
		t, err := s.Get(name)
		if err != nil {
			return "", err
		}
		if expected != nil && !t.SameDefinition(*expected) {
			return "", errors.New(i18n.Text().AppTaskChanged)
		}
		if force && command == "stop" && t.Active() && instance.RequestStop(t.Name, true, nil) {
			return i18n.Text().AppForcedPending, nil
		}
		return "", errBusy
	}
	return control(controller{s, force}, name, command, expected, supervisor.Stopped)
}

type controller struct {
	*Service
	force bool
}

func (c controller) stopTask(t scheduler.Task) error {
	if !c.force {
		stopped := instance.RequestStop(t.Name, false, func() {
			c.unlock()
			c.unlock = nil
		})
		if c.unlock == nil {
			var err error
			c.unlock, err = acquire("manage", 20000)
			if err != nil {
				return err
			}
			if stopped {
				return nil
			}
			// Do not apply a delayed fallback to a changed registration.
			current, err := c.Get(t.Name)
			if err != nil {
				return err
			}
			if current.State == "Unknown" || !current.SameDefinition(t) {
				return errors.New(i18n.Text().AppChangedDuringStop)
			}
			if !current.Active() {
				return nil
			}
		}
	}
	if err := c.Store.Stop(t.Name); err != nil {
		return err
	}
	supervisor.SchedulerStop(t.Name, c.force)
	return nil
}

type taskController interface {
	Get(string) (scheduler.Task, error)
	Start(string) error
	stopTask(scheduler.Task) error
}

func control(s taskController, name, command string, expected *scheduler.Task, stopped func(string)) (string, error) {
	t, err := s.Get(name)
	if err != nil {
		return "", err
	}
	if expected != nil && !t.SameDefinition(*expected) {
		return "", errors.New(i18n.Text().AppTaskChanged)
	}
	if t.State == "Unknown" {
		return "", errors.New(i18n.Text().AppUnknownControl)
	}
	if command == "start" && t.Active() {
		return i18n.Text().AppAlreadyRunning, nil
	}
	// A forced restart still needs permission to start the replacement.
	if (command == "start" || command == "restart") && t.DemandStartDisabled {
		return "", errors.New(i18n.Text().AppDemandStartDisabled)
	}
	original := t
	stopping := (command == "stop" || command == "restart") && t.Active()
	if stopping {
		if err := s.stopTask(t); err != nil {
			return "", err
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			t, err = s.Get(name)
			if err != nil {
				return "", err
			}
			if !t.Active() && (t.State == "Ready" || t.State == "Disabled") {
				break
			}
			if time.Now().After(deadline) {
				return "", errors.New(i18n.Text().AppExitTimeout)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// Task Scheduler may already report Ready during process teardown.
	// Wait for the old supervisor to release its lifetime mutex as well.
	unlock, err := acquire("run:"+t.Name, 15000)
	if err != nil {
		return "", errors.New(i18n.Text().AppSupervisorExitFailed)
	}
	unlock()
	if stopping {
		stopped(original.Name)
		if command == "restart" && !t.SameDefinition(original) {
			if t.DemandStartDisabled {
				return "", fmt.Errorf(i18n.Text().AppRestartFailed, errors.New(i18n.Text().AppDemandStartDisabled))
			}
			return "", errors.New(i18n.Text().AppChangedDuringRestart)
		}
	}
	if command == "stop" {
		return i18n.Text().AppStopped, nil
	}
	if command != "start" && command != "restart" {
		return "", errors.New(i18n.Text().AppUnknownControlCommand)
	}
	if err := s.Start(name); err != nil {
		if stopping {
			return "", fmt.Errorf(i18n.Text().AppRestartFailed, err)
		}
		return "", err
	}
	return i18n.Text().AppStartAccepted, nil
}
