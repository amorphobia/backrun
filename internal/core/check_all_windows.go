package core

import (
	"fmt"
	"strings"

	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
)

// AllReport counts tasks, not individual findings. Each task is counted
// once, at its highest level. Rejected registrations are never probed.
type AllReport struct {
	Tasks    []TaskCheck `json:"tasks"`
	Errors   int         `json:"errors"`
	Warnings int         `json:"warnings"`
	Notices  int         `json:"notices"`
	Skipped  int         `json:"skipped"`
}

type TaskCheck struct {
	Name     string        `json:"name"`
	State    string        `json:"state"`
	Level    string        `json:"level"`
	Checks   []CheckResult `json:"checks"`
	Errors   int           `json:"errors"`
	Warnings int           `json:"warnings"`
	Runtime  *CheckRuntime `json:"runtime"`
}

// Only copy the comparison results. Neither the task definition nor
// process arguments and environment values belong in a diagnostic report.
type CheckRuntime struct {
	ConfigState  string   `json:"configState"`
	ChangedKeys  []string `json:"changedKeys"`
	VersionState string   `json:"versionState"`
}

func CheckAll(tasks []scheduler.Task, skipped int) AllReport {
	return checkAll(tasks, skipped, Runtime)
}

func checkAll(tasks []scheduler.Task, skipped int, runtime func(scheduler.Task) *instance.Details) AllReport {
	report := AllReport{Tasks: make([]TaskCheck, 0, len(tasks)), Skipped: skipped}
	for _, t := range tasks {
		checks, err := Check(t, false)
		if err != nil {
			checks = []CheckResult{{Key: "supervisor", Level: "error", Message: err.Error()}}
		}
		item := TaskCheck{Name: t.Name, State: t.State, Checks: checks, Level: "ok"}
		item.Errors, item.Warnings = CountCheckIssues(checks)
		if item.Errors > 0 {
			item.Level = "error"
		} else if item.Warnings > 0 {
			item.Level = "warning"
		}
		if t.Active() {
			item = item.WithRuntime(runtime(t))
		}
		switch item.Level {
		case "error":
			report.Errors++
		case "warning":
			report.Warnings++
		case "notice":
			report.Notices++
		}
		report.Tasks = append(report.Tasks, item)
	}
	return report
}

// WithRuntime refreshes an active task's notices without probing files again.
// Cap the shared slice at the last file check to preserve the original report.
func (t TaskCheck) WithRuntime(d *instance.Details) TaskCheck {
	n := len(t.Checks)
	for n > 0 && t.Checks[n-1].Level == "notice" {
		n--
	}
	t.Checks = t.Checks[:n:n]
	t.Runtime = nil
	if t.Level == "notice" {
		t.Level = "ok"
	}
	notice := func(key, message string) {
		if t.Level == "ok" {
			t.Level = "notice"
		}
		t.Checks = append(t.Checks, CheckResult{Key: key, Level: "notice", Message: message})
	}
	if d == nil {
		notice("runtime", "运行实例信息不可用")
		return t
	}
	t.Runtime = &CheckRuntime{ConfigState: d.ConfigState, ChangedKeys: d.ChangedKeys, VersionState: d.VersionState}
	switch d.ConfigState {
	case instance.ConfigPending:
		notice("config", d.ConfigText())
	case instance.ConfigUnknown:
		notice("config", "配置生效状态未知")
	}
	switch d.VersionState {
	case instance.VersionDifferent:
		notice("version", "监管器版本与当前 Backrun 不同")
	case instance.VersionUnknown:
		notice("version", "无法确认监管器版本是否一致")
	}
	return t
}

func (r AllReport) Summary() string {
	s := fmt.Sprintf("共 %d 个任务，%d 个错误，%d 个警告，%d 个提示", len(r.Tasks), r.Errors, r.Warnings, r.Notices)
	if r.Skipped > 0 {
		s += fmt.Sprintf("，另跳过 %d 项", r.Skipped)
	}
	return s
}

func (t TaskCheck) LevelText() string { return checkLevelText(t.Level) }

// Keep full paths in the detailed checks. The overview lists the most
// serious findings first, including lower-priority notices on the same task.
func (t TaskCheck) Summary() string {
	var parts []string
	for _, level := range []string{"error", "warning", "notice"} {
		for _, r := range t.Checks {
			if r.Level != level {
				continue
			}
			s := r.Message
			if level != "notice" && r.Key != "definition" && !strings.Contains(s, r.Label()) {
				s = r.Label() + s
			}
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "，")
}
