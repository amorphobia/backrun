// Package core coordinates operations shared by the CLI and GUI.
package core

import (
	"errors"
	"os"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/supervisor"
)

type Service struct {
	*scheduler.Store
	unlock func()
	resume func()
}

// Serialize read/modify/write operations across CLI processes, including the
// complete stop-wait-start sequence. Read-only commands need no management lock.
func Open(command, name string) (*Service, error) {
	return open(command, name, command == "add")
}

func open(command, name string, createFolder bool) (*Service, error) {
	s := new(Service)
	var err error
	switch command {
	case "list", "get", "status", "info", "export", "check", "log":
	default:
		s.unlock, err = acquire("manage", 20000)
		if err != nil {
			return nil, err
		}
	}
	// Keep an expiring timer from launching another process while the stop
	// request is connecting to COM. Failed requests release this guard too.
	if command == "stop" || command == "restart" {
		s.resume, err = acquire(retryLock(name), 15000)
		if err != nil {
			s.unlock()
			return nil, err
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
	if s.resume != nil {
		s.resume()
	}
	if s.unlock != nil {
		s.unlock()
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
		return supervisor.ConfigError(name, errors.New("没有已调度的实例"))
	}
	self, err := os.Executable()
	if err != nil {
		return supervisor.ConfigError(name, err)
	}
	if self != t.Command {
		a, e1 := os.Stat(self)
		b, e2 := os.Stat(t.Command)
		if e1 != nil || e2 != nil || !os.SameFile(a, b) {
			return supervisor.ConfigError(name, errors.New("监管程序与注册路径不一致"))
		}
	}
	release, err := acquire("run:"+t.Name, 0)
	if err != nil {
		return supervisor.ConfigError(name, err)
	}
	defer release()
	return supervisor.Run(t.Name, t.Config, func() error {
		resume, err := acquire(retryLock(t.Name), 30000)
		if err == nil {
			resume()
		}
		return err
	})
}

func (s *Service) Control(name, command string) (string, error) {
	return control(s, name, command, nil, supervisor.Stopped)
}

// ControlUnchanged acts on the registration shown to the user. A task with
// the same name may now point at a different program.
func (s *Service) ControlUnchanged(original scheduler.Task, command string) (string, error) {
	return control(s, original.Name, command, &original, supervisor.Stopped)
}

type taskController interface {
	Get(string) (scheduler.Task, error)
	Start(string) error
	Stop(string) error
}

func control(s taskController, name, command string, expected *scheduler.Task, stopped func(string)) (string, error) {
	t, err := s.Get(name)
	if err != nil {
		return "", err
	}
	if expected != nil && !t.SameDefinition(*expected) {
		return "", errors.New("任务已被其他进程修改，请刷新后重试")
	}
	if t.State == "Unknown" {
		return "", errors.New("调度器状态未知，无法安全启停")
	}
	if command == "start" && t.Active() {
		return "任务已在运行或排队", nil
	}
	stopping := (command == "stop" || command == "restart") && t.Active()
	if stopping {
		if err := s.Stop(name); err != nil {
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
				return "", errors.New("等待旧实例退出超时，未请求新实例")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// Task Scheduler may already report Ready during process teardown.
	// Wait for the old supervisor to release its lifetime mutex as well.
	unlock, err := acquire("run:"+t.Name, 15000)
	if err != nil {
		return "", errors.New("等待旧监管进程退出失败，未请求新实例")
	}
	unlock()
	if stopping {
		stopped(t.Name)
	}
	if command == "stop" {
		return "任务已停止", nil
	}
	if command != "start" && command != "restart" {
		return "", errors.New("未知的启停命令")
	}
	if err := s.Start(name); err != nil {
		return "", err
	}
	return "调度器已接受启动请求，目标程序的运行结果请通过 status 查看", nil
}
