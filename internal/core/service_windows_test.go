package core

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
)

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
	if _, err := repair(task, exe, self, update); err != nil || writes != 0 {
		t.Fatal("changed a valid copy")
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	if _, err := repair(task, exe, self, update); !errors.Is(err, fail) || writes != 1 {
		t.Fatal("update error lost")
	}
	task.Command = exe
	if _, err := repair(task, exe, self, update); err != nil || writes != 1 {
		t.Fatal("not idempotent")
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
