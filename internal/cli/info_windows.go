package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/resultcode"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/winargs"
)

// status exposes only scheduler state and live instance details, never the
// target's command line, files or environment.
type taskStatus struct {
	Name              string            `json:"name"`
	State             string            `json:"state"`
	Autostart         bool              `json:"autostart"`
	AutostartDelay    string            `json:"autostartDelay"`
	LastRun           *string           `json:"lastRun"`
	LastResult        *uint32           `json:"lastResult"`
	LastResultMessage *string           `json:"lastResultMessage"`
	Runtime           *instance.Details `json:"runtime"`
}

type taskInfo struct {
	taskStatus
	Description       string       `json:"description"`
	Executable        string       `json:"executable"`
	Arguments         []string     `json:"arguments"`
	WorkingDirectory  string       `json:"workingDirectory"`
	Environment       []envDetails `json:"environment"`
	Stdin             string       `json:"stdin"`
	Stdout            string       `json:"stdout"`
	Stderr            string       `json:"stderr"`
	LogTimestamp      string       `json:"logTimestamp"`
	LogRotate         string       `json:"logRotate"`
	LogRotateSize     string       `json:"logRotateSize"`
	LogRotateInterval string       `json:"logRotateInterval"`
	LogRotateKeep     uint64       `json:"logRotateKeep"`
	Restart           string       `json:"restart"`
	RestartDelay      string       `json:"restartDelay"`
	RestartMaxDelay   string       `json:"restartMaxDelay"`
	RestartLimit      uint64       `json:"restartLimit"`
	RestartResetAfter string       `json:"restartResetAfter"`
	StopMethod        string       `json:"stopMethod"`
	StopTimeout       string       `json:"stopTimeout"`
	Supervisor        string       `json:"supervisor"`
	TaskPath          string       `json:"taskPath"`
}

func describeStatus(t scheduler.Task) taskStatus {
	s := taskStatus{
		Name: t.Name, State: t.State, LastResult: t.LastResult,
		Autostart: t.Config.Autostart, AutostartDelay: config.FormatAutostartDelay(t.Config.AutostartDelay),
	}
	if t.LastRun != "" {
		// Task Scheduler supplies local wall time without a UTC offset.
		local := strings.Replace(t.LastRun, " ", "T", 1)
		s.LastRun = &local
	}
	return s
}

func historyText(t scheduler.Task) (string, string) {
	unknown := i18n.Text().CLIUnknown
	return cmp.Or(t.LastRun, unknown), resultcode.Text(t.LastResult, unknown)
}

func argumentText(args []string) string {
	return cmp.Or(winargs.Format(args), i18n.Text().CLINone)
}

// Align values and continuation lines by terminal cells in both languages.
// An empty row separates groups. Status uses a tab instead of column padding.
type detailRows [][2]string

func (rows detailRows) text(sep string) string {
	width := 12
	if sep == "" {
		for _, row := range rows {
			width = max(width, displayCells(row[0])+2)
		}
	}
	var b strings.Builder
	for _, row := range rows {
		if row[0] != "" {
			gap, value := sep, row[1]
			if gap == "" {
				gap = strings.Repeat(" ", width-displayCells(row[0]))
				value = strings.ReplaceAll(value, "\n", "\n"+strings.Repeat(" ", width))
			}
			b.WriteString(row[0] + gap + value)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func runtimeRows(t scheduler.Task, d *instance.Details) detailRows {
	m := i18n.Text()
	var rows detailRows
	row := func(label, value string) { rows = append(rows, [2]string{label, value}) }
	if d == nil {
		if t.Active() {
			row(m.CLIRuntime, m.CLIUnknown)
			row(m.CLIConfigState, m.CLIUnknown)
		}
		return rows
	}
	row(m.CLIPhase, d.PhaseText())
	row(m.CLISupervisorProcess, fmt.Sprintf("PID %d", d.SupervisorPID))
	row(m.CLISupervisorVersion, singleLine(d.BuildText()))
	if d.VersionState == instance.VersionDifferent {
		row(m.CLICurrentVersion, singleLine(instance.CurrentBuildText()))
		row(m.CLIVersionState, m.CLIVersionMismatch)
	}
	row(m.CLIConfigState, d.ConfigText())
	if d.StopMethod != "" {
		stop := singleLine(d.StopMethod)
		if d.StopMethod != "force" && d.StopTimeout != "" {
			stop = fmt.Sprintf(m.CLILiveStopTimeout, stop, singleLine(d.StopTimeout))
		}
		row(m.CLILiveStopPolicy, stop)
	}
	if d.ProcessPID != nil {
		row(m.CLITargetProcess, fmt.Sprintf("PID %d", *d.ProcessPID))
	}
	start, duration := m.CLICurrentStart, m.CLICurrentDuration
	if d.Phase == instance.Waiting {
		start, duration = m.CLIPreviousStart, m.CLIPreviousDuration
	}
	row(start, d.StartedAt.Local().Format(time.DateTime))
	row(duration, d.UptimeText())
	row(m.CLIRestartTotal, fmt.Sprintf(m.CLICount, d.RestartCount))
	if consecutive := d.ConsecutiveText(); consecutive != "" {
		row(m.CLIConsecutive, consecutive)
	}
	if d.Phase == instance.Waiting && d.RestartDelay != "" {
		row(m.CLICurrentDelay, singleLine(d.RestartDelay))
	}
	if d.NextRestartAt != nil {
		row(m.CLINextRestart, d.NextRestartAt.Local().Format(time.DateTime))
	}
	return rows
}

func runtimeText(t scheduler.Task, d *instance.Details, sep string) string {
	return runtimeRows(t, d).text(sep)
}

func status(out io.Writer, t scheduler.Task, asJSON bool) error {
	s := describeStatus(t)
	s.Runtime = core.Runtime(t)
	if asJSON {
		s.LastResultMessage = resultcode.Describe(s.LastResult)
		return json.NewEncoder(out).Encode(s)
	}
	last, result := historyText(t)
	_, err := fmt.Fprintf(out, i18n.Text().CLIStatus,
		s.Name, s.State, t.Config.AutostartText(), last, result, runtimeText(t, s.Runtime, "\t"))
	return err
}

func describeTask(t scheduler.Task) taskInfo {
	// Resolve defaults and retain saved values exactly as get would.
	values := make(map[string]string)
	for _, setting := range t.Config.Settings() {
		values[setting.Key] = setting.Value
	}
	return taskInfo{
		taskStatus: describeStatus(t), Description: t.Config.Description,
		Executable: t.Config.Executable, Arguments: t.Config.Arguments, WorkingDirectory: values["working-directory"],
		Environment: describeEnv(t.Config.Environment),
		Stdin:       values["stdin"], Stdout: values["stdout"], Stderr: values["stderr"],
		LogTimestamp: values["log-timestamp"], LogRotate: values["log-rotate"],
		LogRotateSize: values["log-rotate-size"], LogRotateInterval: values["log-rotate-interval"],
		LogRotateKeep: t.Config.RotationKeep(),
		Restart:       values["restart"], RestartDelay: values["restart-delay"],
		RestartMaxDelay: values["restart-max-delay"], RestartLimit: t.Config.Limit(),
		RestartResetAfter: values["restart-reset-after"],
		StopMethod:        values["stop-method"], StopTimeout: values["stop-timeout"],
		Supervisor: t.Command, TaskPath: scheduler.TaskPath(t.Name),
	}
}

func (item taskInfo) streamRows() detailRows {
	m := i18n.Text()
	keep := m.CLIUnlimited
	if item.LogRotateKeep != 0 {
		keep = strconv.FormatUint(item.LogRotateKeep, 10)
	}
	return detailRows{
		{m.CLIStdin, item.Stdin},
		{m.CLIStdout, item.Stdout},
		{m.CLIStderr, item.Stderr},
		{m.AppLabelLogTimestamp, item.LogTimestamp},
		{m.AppLabelLogRotate, item.LogRotate},
		{m.AppLabelLogRotateSize, item.LogRotateSize},
		{m.AppLabelLogRotateInterval, item.LogRotateInterval},
		{m.AppLabelLogRotateKeep, keep},
	}
}

func (item taskInfo) policyRows() detailRows {
	m := i18n.Text()
	limit := m.CLIUnlimited
	if item.RestartLimit != 0 {
		limit = fmt.Sprintf(m.CLICount, item.RestartLimit)
	}
	timeout := item.StopTimeout
	if item.StopMethod == "force" {
		timeout = fmt.Sprintf(m.CLIUnusedTimeout, timeout)
	}
	return detailRows{
		{m.CLIRestartPolicy, item.Restart},
		{m.CLIRestartDelay, item.RestartDelay},
		{m.CLIMaxDelay, cmp.Or(item.RestartMaxDelay, m.CLIFixedDelay)},
		{m.CLIRestartLimit, limit},
		{m.CLIResetAfter, item.RestartResetAfter},
		{m.CLIStopMethod, item.StopMethod},
		{m.CLIStopTimeout, timeout},
	}
}

func info(out io.Writer, t scheduler.Task, asJSON bool) error {
	item := describeTask(t)
	item.Runtime = core.Runtime(t)
	if asJSON {
		item.LastResultMessage = resultcode.Describe(item.LastResult)
		if item.Arguments == nil {
			item.Arguments = []string{}
		}
		return json.NewEncoder(out).Encode(item)
	}
	last, result := historyText(t)
	m := i18n.Text()
	rows := detailRows{
		{m.CLITaskName, item.Name},
		{m.CLITaskDescription, cmp.Or(singleLine(item.Description), m.CLINone)},
		{m.CLITaskState, item.State},
		{m.CLIStartAtLogon, t.Config.AutostartText()},
		{},
		{m.CLIExecutable, item.Executable},
		{m.CLIArguments, argumentText(item.Arguments)},
		{m.CLIWorkingDirectory, item.WorkingDirectory},
		{m.CLIEnvironment, envInfoText(item.Environment)},
		{},
	}
	rows = append(rows, item.streamRows()...)
	rows = append(rows, [2]string{})
	rows = append(rows, item.policyRows()...)
	rows = append(rows, detailRows{
		{},
		{m.CLILastRun, last},
		{m.CLILastResult, result},
		{},
		{m.CLISupervisorPath, item.Supervisor},
		{m.CLITaskPath, item.TaskPath},
	}...)
	rows = append(rows, runtimeRows(t, item.Runtime)...)
	_, err := io.WriteString(out, rows.text(""))
	return err
}
