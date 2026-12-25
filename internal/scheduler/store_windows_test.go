package scheduler

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestTaskHistory(t *testing.T) {
	const notRun = int32(windows.SCHED_S_TASK_HAS_NOT_RUN)
	for _, tm := range []time.Time{{}, time.Date(1999, 11, 30, 0, 0, 0, 0, time.Local)} {
		if last, code := taskHistory(tm, notRun, true); last != "" || code != nil {
			t.Fatalf("unexpected history for a new task: %q, %v", last, code)
		}
	}
	tm := time.Date(2026, 12, 25, 9, 30, 0, 0, time.Local)
	for _, result := range []int32{0, notRun, -1} {
		last, code := taskHistory(tm, result, true)
		if last != "2026-12-25 09:30:00" || code == nil || *code != uint32(result) {
			t.Fatalf("lost real history for exit code %d: %q, %v", result, last, code)
		}
	}
	if last, code := taskHistory(tm, 0, false); last == "" || code != nil {
		t.Errorf("missing result changed run time or became success: %q, %v", last, code)
	}
}
