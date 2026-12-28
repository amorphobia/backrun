package core

import (
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
)

// Runtime only looks up a verified, active registration by its canonical name.
// An older supervisor or an inaccessible snapshot is not a scheduler error.
func Runtime(t scheduler.Task) *instance.Details {
	if !t.Active() {
		return nil
	}
	return instance.Read(t.Name, t.Config)
}
