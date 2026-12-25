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

// Repair never treats a denied or transiently unavailable path as missing.
func (s *Service) Repair() ([]RepairResult, []error, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	self, err := os.Stat(exe)
	if err != nil {
		return nil, nil, err
	}
	tasks, warnings, err := s.List()
	if err != nil {
		return nil, nil, err
	}
	results := make([]RepairResult, 0, len(tasks))
	for _, t := range tasks {
		message, err := repair(t, exe, self, s.Update)
		results = append(results, RepairResult{t.Name, message, err})
	}
	return results, warnings, nil
}

func repair(t scheduler.Task, exe string, self os.FileInfo, update func(scheduler.Task, scheduler.Task) error) (string, error) {
	old, err := os.Stat(t.Command)
	switch {
	case err == nil && os.SameFile(self, old):
		return "路径有效，无需修复", nil
	case err == nil && !old.IsDir():
		return fmt.Sprintf("保留已有副本 %s", t.Command), nil
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return "", err
	}
	next := t
	next.Command = exe
	if err := update(t, next); err != nil {
		return "", err
	}
	return fmt.Sprintf("已修复 %s → %s", t.Command, exe), nil
}
