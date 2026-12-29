package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"strings"
	"unicode"

	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/version"
	"golang.org/x/text/width"
)

func printVersion(out io.Writer) error {
	revision, modified := version.Revision()
	if revision == "" {
		revision = i18n.Text().CLIUnknown
	} else if modified {
		revision += "-dirty"
	}
	_, err := fmt.Fprintf(out, i18n.Text().CLIVersion,
		version.Number, revision, runtime.GOOS, runtime.GOARCH, runtime.Version())
	return err
}

type checkReport struct {
	Name     string             `json:"name"`
	Checks   []core.CheckResult `json:"checks"`
	Errors   int                `json:"errors"`
	Warnings int                `json:"warnings"`
}

func inspectTask(t scheduler.Task, preview bool) (checkReport, error) {
	results, err := core.Check(t, preview)
	if err != nil {
		return checkReport{}, err
	}
	errors, warnings := core.CountCheckIssues(results)
	return checkReport{Name: t.Name, Checks: results, Errors: errors, Warnings: warnings}, nil
}

func (r checkReport) writeText(out io.Writer, issuesOnly bool) error {
	for _, item := range r.Checks {
		if issuesOnly && item.Level == "ok" {
			continue
		}
		detail := item.Message
		if item.Path != "" {
			detail = singleLine(item.Path) + "  " + detail
		}
		if _, err := fmt.Fprintf(out, "[%s]  %s    %s\n", item.LevelText(), item.Label(), detail); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(out, i18n.Text().CLICheckTotals, r.Errors, r.Warnings)
	return err
}

func check(out io.Writer, t scheduler.Task, asJSON bool) error {
	report, err := inspectTask(t, false)
	if err != nil {
		return err
	}
	if asJSON {
		err = json.NewEncoder(out).Encode(report)
	} else if _, err = fmt.Fprintf(out, i18n.Text().CLICheckTaskName, report.Name); err == nil {
		err = report.writeText(out, false)
	}
	if err != nil {
		return err
	}
	if report.Errors != 0 {
		return fmt.Errorf(i18n.Text().CLICheckFailed, report.Name)
	}
	return nil
}

// Terminal tables need display cells, rather than bytes or Unicode code points.
func displayCells(s string) int {
	cells := 0
	for _, r := range s {
		if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
			continue
		}
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			cells += 2
		default:
			cells++
		}
	}
	return cells
}

func printCheckAll(out io.Writer, report core.AllReport, asJSON bool) error {
	if asJSON {
		if err := json.NewEncoder(out).Encode(report); err != nil {
			return err
		}
	} else {
		// A single very long name should not push every other row off screen.
		m := i18n.Text()
		nameWidth, levelWidth := displayCells(m.CLITaskName), displayCells(m.CLIResult)
		for _, task := range report.Tasks {
			nameWidth = max(nameWidth, min(32, displayCells(task.Name)))
			levelWidth = max(levelWidth, displayCells(task.LevelText()))
		}
		row := func(name, level, summary string) error {
			gap := strings.Repeat(" ", max(0, nameWidth-displayCells(name))+2)
			if summary != "" {
				level += strings.Repeat(" ", levelWidth-displayCells(level)+2) + summary
			}
			_, err := fmt.Fprintln(out, name+gap+level)
			return err
		}
		if err := row(m.CLITaskName, m.CLIResult, m.CLIDetails); err != nil {
			return err
		}
		for _, task := range report.Tasks {
			if err := row(task.Name, task.LevelText(), task.Summary()); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(out, report.Summary()); err != nil {
			return err
		}
	}
	if report.Errors != 0 {
		return fmt.Errorf(i18n.Text().CLIChecksFailed, report.Errors)
	}
	return nil
}
