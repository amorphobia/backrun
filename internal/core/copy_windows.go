package core

import (
	"errors"
	"slices"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/scheduler"
)

// CopyConfig gives the editor an independent draft of the saved configuration.
// A second instance should not start at logon unless explicitly requested.
func CopyConfig(t scheduler.Task) config.Config {
	c := t.Config
	c.Autostart = false
	c.Arguments = slices.Clone(c.Arguments)
	c.Environment = slices.Clone(c.Environment)
	return c
}

func (s *Service) Copy(name, newName string, autostart bool) error {
	if err := config.ValidateNewName(name, newName); err != nil {
		return err
	}
	current, err := s.Get(name)
	if err != nil {
		return err
	}
	cfg := CopyConfig(current)
	cfg.Autostart = autostart
	return s.Add(newName, cfg)
}

// CopyUnchanged accepts an edited draft only if the saved configuration
// that populated the dialog is still current. Runtime changes are fine.
func (s *Service) CopyUnchanged(original scheduler.Task, newName string, cfg config.Config) error {
	if err := config.ValidateNewName(original.Name, newName); err != nil {
		return err
	}
	current, err := s.Get(original.Name)
	if err != nil {
		return err
	}
	if !current.SameDefinition(original) {
		return errors.New(i18n.Text().AppOriginalChanged)
	}
	return s.Add(newName, cfg)
}
