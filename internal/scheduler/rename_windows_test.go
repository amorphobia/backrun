package scheduler

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

type renameTestStore struct {
	calls                              []string
	getErr, removeOldErr, removeNewErr error
}

func (s *renameTestStore) Get(name string) (Task, error) {
	s.calls = append(s.calls, "get "+name)
	return Task{Name: name}, s.getErr
}

func (s *renameTestStore) RemoveUnchanged(t Task) error {
	s.calls = append(s.calls, "remove "+t.Name)
	if t.Name == "old" {
		return s.removeOldErr
	}
	return s.removeNewErr
}

func TestFinishRename(t *testing.T) {
	verify := errors.New("read-back failed")
	changed := errors.New("task changed")
	missing := errors.New("task missing")
	running := errors.New("task started")
	for _, tc := range []struct {
		name                                          string
		verifyErr, removeOldErr, getErr, removeNewErr error
		calls                                         []string
		message                                       string
	}{
		{"verified", nil, nil, nil, nil, []string{"remove old"}, ""},
		{"verification failed", verify, nil, nil, nil, []string{"get old", "remove new"}, "已撤销"},
		{"source changed", nil, changed, nil, nil, []string{"remove old", "get old", "remove new"}, "已撤销"},
		{"source missing", nil, missing, missing, nil, []string{"remove old", "get old"}, "未删除新任务"},
		{"target changed", verify, nil, nil, changed, []string{"get old", "remove new"}, "回滚失败"},
		{"target started", nil, changed, nil, running, []string{"remove old", "get old", "remove new"}, "回滚失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &renameTestStore{getErr: tc.getErr, removeOldErr: tc.removeOldErr, removeNewErr: tc.removeNewErr}
			err := finishRename(s, Task{Name: "old"}, Task{Name: "new"}, tc.verifyErr)
			if !slices.Equal(s.calls, tc.calls) {
				t.Fatalf("calls %v, want %v", s.calls, tc.calls)
			}
			if tc.message == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), "old") || !strings.Contains(err.Error(), "new") {
				t.Fatalf("expected %q and both names, got %v", tc.message, err)
			}
			for _, cause := range []error{tc.verifyErr, tc.removeOldErr, tc.getErr, tc.removeNewErr} {
				if cause != nil && !errors.Is(err, cause) {
					t.Errorf("missing cause %v in %v", cause, err)
				}
			}
		})
	}
}
