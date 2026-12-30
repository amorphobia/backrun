package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/scheduler"
)

type RepairResult struct {
	Name, Message string
	Err           error
}

func currentSupervisor() (string, os.FileInfo, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", nil, err
	}
	self, err := os.Stat(exe)
	if err != nil {
		return "", nil, err
	}
	if !self.Mode().IsRegular() {
		return "", nil, errors.New(i18n.Text().AppCheckFile)
	}
	return exe, self, nil
}

// SupervisorAction classifies the registered path independently of any
// running instance. Only a definitely broken path qualifies for bulk repair.
func SupervisorAction(t scheduler.Task) (string, error) {
	_, self, err := currentSupervisor()
	if err != nil {
		return "", err
	}
	return supervisorAction(t.Command, self)
}

func supervisorAction(path string, self os.FileInfo) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New(i18n.Text().AppCheckAbsolute)
	}
	if config.IsSpecialPath(path) {
		return "", errors.New(i18n.Text().AppCheckDevice)
	}
	old, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "repair", nil
	case err != nil:
		return "", err
	case old.IsDir():
		return "repair", nil
	case !old.Mode().IsRegular():
		return "", errors.New(i18n.Text().AppCheckFile)
	case os.SameFile(self, old):
		return "", nil
	default:
		return "rebind", nil
	}
}

// RepairTask applies the action offered for a GUI snapshot. Recheck the
// path first, then let Store.Update verify the saved definition before
// writing. A repaired or replaced file must not turn repair into rebind.
func (s *Service) RepairTask(t scheduler.Task, action string) error {
	exe, self, err := currentSupervisor()
	if err != nil {
		return err
	}
	current, err := supervisorAction(t.Command, self)
	if err != nil {
		return err
	}
	if current == "" || current != action {
		return errors.New(i18n.Text().AppRepairChanged)
	}
	return updateSupervisor(t, exe, s.Update)
}

// Repair can scan for broken paths or explicitly rebind one task.
func (s *Service) Repair(name string, dryRun, rebind bool) ([]RepairResult, []error, error) {
	if rebind && name == "" {
		return nil, nil, errors.New(i18n.Text().AppRebindOne)
	}
	exe, self, err := currentSupervisor()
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
		return fmt.Sprintf(i18n.Text().AppRepairPreview, t.Command, exe, action), nil
	}
	if !change {
		if t.Command != exe {
			return fmt.Sprintf("%s %s", action, t.Command), nil
		}
		return action, nil
	}
	if err := updateSupervisor(t, exe, update); err != nil {
		return "", err
	}
	return fmt.Sprintf(i18n.Text().AppRepairDone, action, t.Command, exe), nil
}

// Task Scheduler uses the new path on the next launch. The existing
// supervisor and its automatic retries keep using the running executable.
func updateSupervisor(t scheduler.Task, exe string, update func(scheduler.Task, scheduler.Task) error) error {
	next := t
	next.Command = exe
	return update(t, next)
}

func repairAction(t scheduler.Task, exe string, self os.FileInfo, rebind bool) (string, bool, error) {
	if rebind {
		// Explicit rebinding selects a path, even when two links currently
		// resolve to the same file. Their targets may diverge on upgrade.
		if t.Command == exe {
			return i18n.Text().AppAlreadyBound, false, nil
		}
		return i18n.Text().AppRebind, true, nil
	}
	action, err := supervisorAction(t.Command, self)
	if err != nil {
		return "", false, err
	}
	switch action {
	case "repair":
		return i18n.Text().AppRepair, true, nil
	case "rebind":
		return i18n.Text().AppKeepCopy, false, nil
	default:
		return i18n.Text().AppPathValid, false, nil
	}
}
