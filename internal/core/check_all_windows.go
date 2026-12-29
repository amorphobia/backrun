package core

import (
	"fmt"
	"strings"

	"github.com/amorphobia/backrun/internal/i18n"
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
		notice("runtime", i18n.Text().AppRuntimeUnavailable)
		return t
	}
	t.Runtime = &CheckRuntime{ConfigState: d.ConfigState, ChangedKeys: d.ChangedKeys, VersionState: d.VersionState}
	switch d.ConfigState {
	case instance.ConfigPending:
		notice("config", d.ConfigText())
	case instance.ConfigUnknown:
		notice("config", i18n.Text().AppConfigUnknown)
	}
	switch d.VersionState {
	case instance.VersionDifferent:
		notice("version", i18n.Text().AppVersionMismatch)
	case instance.VersionUnknown:
		notice("version", i18n.Text().AppVersionUnconfirmed)
	}
	return t
}

func (r AllReport) Summary() string {
	s := fmt.Sprintf(i18n.Text().AppCheckTotals, len(r.Tasks), r.Errors, r.Warnings, r.Notices)
	if r.Skipped > 0 {
		s += fmt.Sprintf(i18n.Text().AppCheckSkipped, r.Skipped)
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
				s = fmt.Sprintf(i18n.Text().AppCheckIssue, r.Label(), s)
			}
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, i18n.Text().AppSummarySeparator)
}
