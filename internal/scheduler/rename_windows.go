package scheduler

import (
	"errors"
	"fmt"

	"github.com/amorphobia/backrun/internal/config"
)

func (s *Store) Rename(name, newName string) error {
	return s.rename(name, newName, nil)
}

// RenameUnchanged rejects a stale dialog even if its task has since stopped.
func (s *Store) RenameUnchanged(original Task, newName string) error {
	return s.rename(original.Name, newName, &original)
}

func (s *Store) rename(name, newName string, expected *Task) error {
	if err := config.ValidateNewName(name, newName); err != nil {
		return err
	}
	var b batch
	defer b.close()
	old, def, err := s.inspect(&b, s.registered(&b, name))
	if err != nil {
		return err
	}
	if err := old.RequireStopped(); err != nil {
		return err
	}
	if expected != nil && (!old.SameDefinition(*expected) || old.State != expected.State) {
		return errors.New("原任务已被其他进程修改，请刷新后重试")
	}

	// Edit a detached definition, preserving the original supervisor path,
	// trigger details, disabled state and unrelated Task Scheduler settings.
	next := Task{Name: newName, Command: old.Command, HasLogon: old.HasLogon, Config: old.Config, State: old.State}
	action := b.object(b.object(def, "Actions"), "Item", 1)
	b.put(action, "Arguments", actionArgs(newName))
	b.put(b.object(def, "RegistrationInfo"), "URI", TaskPath(newName))
	if err := s.register(&b, def, next, taskCreate); err != nil {
		return err
	}
	return finishRename(s, old, next, s.verifySaved(next, taskCreate))
}

type renameStore interface {
	Get(string) (Task, error)
	RemoveUnchanged(Task) error
}

// The caller holds the management lock. External scheduler clients can still
// run, replace or remove either task, so both deletes must recheck ownership,
// the definition and the stopped state. Never delete the only known copy.
func finishRename(s renameStore, old, next Task, verifyErr error) error {
	err := verifyErr
	if err == nil {
		err = s.RemoveUnchanged(old)
		if err == nil {
			return nil
		}
		err = fmt.Errorf("删除原任务 %q 失败: %w", old.Name, err)
	}
	if _, checkErr := s.Get(old.Name); checkErr != nil {
		return fmt.Errorf("重命名未完成: %w。无法确认原任务 %q，未删除新任务 %q: %w", err, old.Name, next.Name, checkErr)
	}
	if undoErr := s.RemoveUnchanged(next); undoErr != nil {
		return fmt.Errorf("重命名未完成: %w。回滚失败，请检查原任务 %q 和新任务 %q: %w", err, old.Name, next.Name, undoErr)
	}
	return fmt.Errorf("重命名失败，已撤销新任务 %q，保留原任务 %q: %w", next.Name, old.Name, err)
}
