package core

import (
	"errors"
	"fmt"
	"os"

	"github.com/amorphobia/backrun/internal/scheduler"
)

type RepairResult struct {
	Name, Message string
	Err           error
}

// Repair can scan for broken paths or explicitly rebind one stopped task.
func (s *Service) Repair(name string, dryRun, rebind bool) ([]RepairResult, []error, error) {
	if rebind && name == "" {
		return nil, nil, errors.New("重新绑定必须指定单个任务名")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	self, err := os.Stat(exe)
	if err != nil {
		return nil, nil, err
	}
	var tasks []scheduler.Task
	var warnings []error
	if name == "" {
		tasks, warnings, err = s.List()
		if err != nil {
			return nil, nil, err
		}
	} else {
		t, err := s.Get(name)
		if err != nil {
			return nil, nil, err
		}
		tasks = []scheduler.Task{t}
	}
	update := s.Update
	if rebind {
		// Recheck the stopped state immediately before writing.
		update = s.Replace
	}
	if dryRun {
		update = nil
	}
	results := make([]RepairResult, 0, len(tasks))
	for _, t := range tasks {
		message, err := repair(t, exe, self, rebind, update)
		results = append(results, RepairResult{t.Name, message, err})
	}
	return results, warnings, nil
}

// A nil update previews the same decision without a write callback.
func repair(t scheduler.Task, exe string, self os.FileInfo, rebind bool, update func(scheduler.Task, scheduler.Task) error) (string, error) {
	action, change, err := repairAction(t, exe, self, rebind)
	if err != nil {
		return "", err
	}
	if update == nil {
		return fmt.Sprintf("预览（未写入）  注册路径 %s  当前 EXE %s  操作 %s", t.Command, exe, action), nil
	}
	if !change {
		if t.Command != exe {
			return fmt.Sprintf("%s %s", action, t.Command), nil
		}
		return action, nil
	}
	next := t
	next.Command = exe
	if err := update(t, next); err != nil {
		return "", err
	}
	return fmt.Sprintf("已%s %s → %s", action, t.Command, exe), nil
}

func repairAction(t scheduler.Task, exe string, self os.FileInfo, rebind bool) (string, bool, error) {
	if rebind {
		if err := t.RequireStopped(); err != nil {
			return "", false, err
		}
		// Explicit rebinding selects a path, even when two links currently
		// resolve to the same file. Their targets may diverge on upgrade.
		if t.Command == exe {
			return "已绑定当前路径，无需更改", false, nil
		}
		return "重新绑定", true, nil
	}
	// Automatic repairs never treat a denied or transiently unavailable
	// path as missing.
	old, err := os.Stat(t.Command)
	switch {
	case err == nil && os.SameFile(self, old):
		return "路径有效，无需修复", false, nil
	case err == nil && !old.IsDir():
		return "保留已有副本", false, nil
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return "", false, err
	}
	return "修复", true, nil
}
