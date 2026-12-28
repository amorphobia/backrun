package core

import (
	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
)

// Import validates the complete input before opening Task Scheduler. Only an
// actual create may provision the folder. Preview uses the same conflict
// checks under the management lock but never writes to the scheduler.
func Import(name string, c config.Config, replace, dryRun bool) (scheduler.Task, error) {
	if err := config.ValidateName(name); err != nil {
		return scheduler.Task{}, err
	}
	if err := c.Validate(); err != nil {
		return scheduler.Task{}, err
	}
	s, err := open("import", name, !replace && !dryRun)
	if err != nil {
		return scheduler.Task{}, err
	}
	defer s.Close()
	return importTask(s, name, c, replace, dryRun)
}

type importStore interface {
	CheckAvailable(string) error
	Get(string) (scheduler.Task, error)
	Create(scheduler.Task) error
	Replace(old, next scheduler.Task) error
}

func importTask(s importStore, name string, c config.Config, replace, dryRun bool) (scheduler.Task, error) {
	if !replace {
		if err := s.CheckAvailable(name); err != nil {
			return scheduler.Task{}, err
		}
		next, err := newTask(name, c)
		if err == nil && !dryRun {
			err = s.Create(next)
		}
		return next, err
	}

	// Get checks ownership, identity and registration. Use the existing
	// action's spelling and supervisor path, replacing all settings together.
	old, err := s.Get(name)
	if err != nil {
		return scheduler.Task{}, err
	}
	if err := old.RequireStopped(); err != nil {
		return scheduler.Task{}, err
	}
	next := old
	next.Config = c
	next.HasLogon = c.NeedsLogonTrigger()
	if !dryRun {
		err = s.Replace(old, next)
	}
	return next, err
}
