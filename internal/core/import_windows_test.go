package core

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
)

type importFixture struct {
	task      scheduler.Task
	lookupErr error
	writeErr  error
	creates   int
	replaces  int
}

func (f *importFixture) CheckAvailable(string) error {
	if f.task.Name != "" {
		return errors.New("duplicate")
	}
	return f.lookupErr
}

func (f *importFixture) Get(string) (scheduler.Task, error) {
	if f.task.Name == "" {
		return scheduler.Task{}, errors.New("not found")
	}
	return f.task, f.lookupErr
}

func (f *importFixture) Create(next scheduler.Task) error {
	f.creates++
	f.task = next
	return f.writeErr
}

func (f *importFixture) Replace(old, next scheduler.Task) error {
	f.replaces++
	if !reflect.DeepEqual(old, f.task) {
		return errors.New("original definition changed")
	}
	f.task = next
	return f.writeErr
}

func TestImportPreviewAndWrite(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := config.Config{Executable: `C:\new.exe`, Autostart: true, Arguments: []string{"", "arg"}}
	store := new(importFixture)
	preview, err := importTask(store, "Demo", c, false, true)
	if err != nil || store.creates != 0 || store.replaces != 0 || preview.Command != exe || !preview.HasLogon {
		t.Fatalf("create preview: %v, %v", preview, err)
	}
	got, err := importTask(store, "Demo", c, false, false)
	if err != nil || store.creates != 1 || store.replaces != 0 || !reflect.DeepEqual(got, preview) || !reflect.DeepEqual(got, store.task) {
		t.Fatalf("create: %v, %v", got, err)
	}

	old := store.task
	old.State, old.Command = "Disabled", `C:\registered\backrun.exe`
	old.Config.Environment = []config.EnvVar{{Name: "REMOVE_ME", Value: "old"}}
	old.Config.Description, old.Config.Restart = "old", "always"
	store = &importFixture{task: old}
	next := config.Config{Executable: `C:\replacement.exe`}
	preview, err = importTask(store, "demo", next, true, true)
	if err != nil || store.creates != 0 || store.replaces != 0 || !reflect.DeepEqual(store.task, old) {
		t.Fatalf("replacement preview wrote to store or failed: %v", err)
	}
	want := scheduler.Task{Name: "Demo", Command: old.Command, State: old.State, Config: next}
	got, err = importTask(store, "demo", next, true, false)
	if err != nil || store.replaces != 1 || store.creates != 0 || !reflect.DeepEqual(preview, want) ||
		!reflect.DeepEqual(got, want) || !reflect.DeepEqual(store.task, want) {
		t.Fatalf("replacement retained old settings or changed identity: %v, %v", got, err)
	}
}

func TestImportConflict(t *testing.T) {
	c := config.Config{Executable: `C:\app.exe`}
	denied := errors.New("denied")
	for _, tc := range []struct {
		task    scheduler.Task
		err     error
		replace bool
	}{
		{scheduler.Task{Name: "Demo", State: "Ready"}, nil, false},
		{scheduler.Task{}, denied, false},
		{scheduler.Task{}, nil, true},
		{scheduler.Task{Name: "Demo", State: "Ready"}, denied, true},
		{scheduler.Task{Name: "Demo", State: "Running"}, nil, true},
		{scheduler.Task{Name: "Demo", State: "Queued"}, nil, true},
		{scheduler.Task{Name: "Demo", State: "Unknown"}, nil, true},
	} {
		for _, dryRun := range []bool{true, false} {
			store := &importFixture{task: tc.task, lookupErr: tc.err}
			_, err := importTask(store, "Demo", c, tc.replace, dryRun)
			if err == nil || (tc.err != nil && !errors.Is(err, tc.err)) || store.creates != 0 || store.replaces != 0 {
				t.Errorf("conflict %+v, dry run %t: %v", tc, dryRun, err)
			}
		}
	}
	for _, replace := range []bool{false, true} {
		store := &importFixture{writeErr: denied}
		if replace {
			store.task = scheduler.Task{Name: "Demo", State: "Ready"}
		}
		if _, err := importTask(store, "Demo", c, replace, false); !errors.Is(err, denied) {
			t.Errorf("replace=%t: lost registration error: %v", replace, err)
		}
	}
}
