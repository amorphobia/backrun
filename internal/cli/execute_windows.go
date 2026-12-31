package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/logfile"
	"github.com/amorphobia/backrun/internal/resultcode"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/winargs"
)

type summary struct {
	Name              string  `json:"name"`
	State             string  `json:"state"`
	Autostart         bool    `json:"autostart"`
	LastRun           string  `json:"lastRun,omitempty"`
	LastResult        *uint32 `json:"lastResult"`
	LastResultMessage *string `json:"lastResultMessage"`
}

func list(out io.Writer, tasks []scheduler.Task, asJSON bool) error {
	if asJSON {
		items := make([]summary, 0, len(tasks))
		for _, t := range tasks {
			items = append(items, summary{
				Name: t.Name, State: t.State, Autostart: t.Config.Autostart, LastRun: t.LastRun,
				LastResult: t.LastResult, LastResultMessage: resultcode.Describe(t.LastResult),
			})
		}
		return json.NewEncoder(out).Encode(items)
	}
	if _, err := fmt.Fprintln(out, i18n.Text().CLIListHeader); err != nil {
		return err
	}
	for _, t := range tasks {
		if _, err := fmt.Fprintf(out, "%s\t%s\t%t\n", t.Name, t.State, t.Config.Autostart); err != nil {
			return err
		}
	}
	return nil
}

func singleLine(value string) string {
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return strconv.Quote(value)
	}
	return value
}

func printEvents(out io.Writer, entries []eventlog.Entry, r Request) error {
	// Read has already selected the newest matching entries, newest first.
	if !r.Reverse {
		slices.Reverse(entries)
	}
	if r.JSON {
		if entries == nil {
			entries = []eventlog.Entry{}
		}
		return json.NewEncoder(out).Encode(entries)
	}
	if len(entries) == 0 {
		_, err := fmt.Fprintln(out, i18n.Text().CLINoEvents)
		return err
	}
	if _, err := fmt.Fprintln(out, i18n.Text().CLIEventsHeader); err != nil {
		return err
	}
	for _, e := range entries {
		source := i18n.Text().CLIEventSystem
		if e.Scope == "task" {
			source = fmt.Sprintf(i18n.Text().CLIEventTask, singleLine(e.Name))
		}
		if _, err := fmt.Fprintf(out, "%s\t%s\t%d\t%s\t%s\n", e.Time.Local().Format(time.DateTime),
			e.LevelText(), e.ID, source, singleLine(e.Message)); err != nil {
			return err
		}
	}
	return nil
}

func get(out io.Writer, c config.Config, key string) error {
	switch key {
	case "env":
		return listEnv(out, c)
	case "arguments":
		_, err := fmt.Fprintln(out, winargs.Format(c.Arguments))
		return err
	}
	if key != "" {
		value, err := c.Get(key)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, value)
		return err
	}
	for _, s := range c.Settings() {
		if s.IsDefault {
			continue
		}
		if _, err := fmt.Fprintf(out, "%s\t%s\n", s.Key, singleLine(s.Value)); err != nil {
			return err
		}
	}
	return listEnv(out, c)
}

func Execute(r Request, in io.Reader, out, diag io.Writer) error {
	if r.Command == "version" {
		return printVersion(out)
	}
	// Event history remains available even after a task is removed.
	if r.Command == "events" {
		entries, err := eventlog.Read(eventlog.Query{Name: r.Name, System: r.System, Limit: r.Limit})
		if err != nil {
			return err
		}
		return printEvents(out, entries, r)
	}
	// Finish reading the XML (possibly from another Backrun process)
	// before opening the scheduler or taking the management lock.
	if r.Command == "import" {
		return importTask(r, in, out)
	}
	s, err := core.Open(r.serviceCommand(), r.Name)
	if err != nil {
		return err
	}
	if r.Command == "list" || r.Command == "check" && r.All {
		tasks, warnings, err := s.List()
		s.Close()
		if err != nil {
			return err
		}
		for _, w := range warnings {
			fmt.Fprintln(diag, i18n.Text().CLISkipped, w)
		}
		if r.Command == "check" {
			return printCheckAll(out, core.CheckAll(tasks, len(warnings)), r.JSON)
		}
		return list(out, tasks, r.JSON)
	}
	switch r.Command {
	case "check", "export", "get", "info", "log", "status":
		t, err := s.Get(r.Name)
		s.Close()
		if err != nil {
			return err
		}
		return showTask(r, t, out, diag)
	default:
		return manage(s, r, out, diag)
	}
}

func (r Request) serviceCommand() string {
	switch {
	case r.Command == "stop" && r.Force:
		// Allow a forced stop to interrupt another client's graceful wait.
		return "force-stop"
	case r.Command == "repair" && r.DryRun:
		return "repair-preview"
	default:
		return r.Command
	}
}

func showTask(r Request, t scheduler.Task, out, diag io.Writer) error {
	switch r.Command {
	case "check":
		return check(out, t, r.JSON)
	case "export":
		return exportTask(r, t, out)
	case "get":
		if r.Key == "env" && r.Env.Name != "" {
			return getEnvValue(out, t.Config, r.Env.Name)
		}
		return get(out, t.Config, r.Key)
	case "info":
		return info(out, t, r.JSON)
	case "log":
		path, stream, err := logfile.Select(t.Config, r.Stream)
		if err != nil {
			return err
		}
		if d := core.Runtime(t); d != nil && slices.Contains(d.ChangedKeys, stream) {
			fmt.Fprintf(diag, i18n.Text().CLIPendingStream, stream)
		}
		return logfile.OpenCLI(path, r.GUI)
	case "status":
		return status(out, t, r.JSON)
	default:
		return errors.New(i18n.Text().CLIUnknownOperation)
	}
}

type taskManager interface {
	Close()
	Repair(string, bool, bool) ([]core.RepairResult, []error, error)
	ConfigureEnv(string, config.EnvVar, bool) error
	ConfigureArguments(string, []string) error
	Configure(string, string, *string) error
	Control(string, string) (string, error)
	ControlForce(string, string) (string, error)
	Add(string, config.Config) error
	Copy(string, string, bool) error
	Rename(string, string) error
	Remove(string) error
}

// A pipe can block indefinitely. Release the management and retry locks
// before writing even the first warning or success message.
func manage(s taskManager, r Request, out, diag io.Writer) error {
	if r.Command == "repair" {
		results, warnings, err := s.Repair(r.Name, r.DryRun, r.Rebind)
		s.Close()
		if err != nil {
			return err
		}
		return printRepair(out, diag, results, warnings, r.DryRun)
	}
	message, err := changeTask(s, r)
	s.Close()
	if err != nil {
		return err
	}
	return printSuccess(out, message)
}

func changeTask(s taskManager, r Request) (string, error) {
	m := i18n.Text()
	switch r.Command {
	case "set", "reset":
		if config.IsEnvKey(r.Key) {
			err := s.ConfigureEnv(r.Name, r.Env, r.Command == "reset")
			return fmt.Sprintf(m.CLIEnvironmentUpdated, r.Name), err
		}
		var err error
		if r.Key == "arguments" {
			err = s.ConfigureArguments(r.Name, r.Config.Arguments)
		} else {
			var value *string
			if r.Command == "set" {
				value = &r.Value
			}
			err = s.Configure(r.Name, r.Key, value)
		}
		return fmt.Sprintf(m.CLISettingUpdated, r.Name, r.Key), err
	case "start", "stop", "restart":
		control := s.Control
		if r.Force {
			control = s.ControlForce
		}
		message, err := control(r.Name, r.Command)
		return fmt.Sprintf("%s: %s\n", r.Name, message), err
	case "add":
		return fmt.Sprintf(m.CLITaskRegistered, r.Name), s.Add(r.Name, r.Config)
	case "copy":
		return fmt.Sprintf(m.CLITaskCopied, r.Name, r.NewName), s.Copy(r.Name, r.NewName, r.Config.Autostart)
	case "rename":
		return fmt.Sprintf(m.CLITaskRenamed, r.Name, r.NewName), s.Rename(r.Name, r.NewName)
	case "remove":
		return fmt.Sprintf(m.CLITaskRemoved, r.Name), s.Remove(r.Name)
	default:
		return "", errors.New(m.CLIUnknownOperation)
	}
}

func printSuccess(out io.Writer, message string) error {
	if _, err := io.WriteString(out, message); err != nil {
		return fmt.Errorf(i18n.Text().CLIResultWriteFailed, err)
	}
	return nil
}

func printWarnings(diag io.Writer, warnings []error) error {
	for _, w := range warnings {
		if _, err := fmt.Fprintln(diag, i18n.Text().CLISkipped, w); err != nil {
			return err
		}
	}
	return nil
}

func printRepair(out, diag io.Writer, results []core.RepairResult, warnings []error, dryRun bool) error {
	warnErr := printWarnings(diag, warnings)
	var outErr error
	if len(results) == 0 {
		_, outErr = fmt.Fprintln(out, i18n.Text().CLINoTasks)
	}
	// The whole batch has run. Collect failures even after stdout breaks.
	var failures []error
	for _, item := range results {
		if item.Err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", item.Name, item.Err))
		} else if outErr == nil {
			_, outErr = fmt.Fprintf(out, "%s: %s\n", item.Name, item.Message)
		}
	}
	if err := errors.Join(warnErr, outErr); err != nil {
		if !dryRun && len(results) > len(failures) {
			err = fmt.Errorf(i18n.Text().CLIRepairWriteFailed, err)
		}
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}
