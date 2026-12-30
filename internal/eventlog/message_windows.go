package eventlog

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/resultcode"
	"github.com/amorphobia/backrun/internal/version"
)

// Only store fields needed to render the event. Wrapped errors can contain
// arguments, environment variables, paths or raw XML.
type Message struct {
	Name string
	args arguments
}

type arguments struct {
	Stage     string  `json:"stage,omitempty"`
	Win32     *uint32 `json:"win32,omitempty"`
	HRESULT   *uint32 `json:"hresult,omitempty"`
	Code      *uint32 `json:"code,omitempty"`
	Count     *uint64 `json:"count,omitempty"`
	Delay     string  `json:"delay,omitempty"`
	Method    string  `json:"method,omitempty"`
	Signals   string  `json:"signals,omitempty"`
	Scheduler bool    `json:"scheduler,omitempty"`
	Label     string  `json:"label,omitempty"`
	Version   string  `json:"version,omitempty"`
	PID       int     `json:"pid,omitempty"`
	Operation string  `json:"operation,omitempty"`
}

type recordData struct {
	V    int        `json:"v"`
	Key  string     `json:"key"`
	Name string     `json:"name"`
	Args *arguments `json:"args"`
}

func Failure(stage string, err error) Message {
	return withError(arguments{Stage: stage}, err)
}

func GUIFailure(operation string, err error) Message {
	return withError(arguments{Operation: operation}, err)
}

func Program(label string, code int, err error) Message {
	return withError(arguments{Label: label, Version: version.Number, PID: os.Getpid(), Code: new(uint32(code))}, err)
}

func withError(a arguments, err error) Message {
	var com interface{ HRESULT() uint32 }
	var errno syscall.Errno
	switch {
	case errors.As(err, &com):
		a.HRESULT = new(com.HRESULT())
	case errors.As(err, &errno):
		a.Win32 = new(uint32(errno))
	}
	return Message{args: a}
}

func ParseFailure() Message            { return Message{} }
func Registration(name string) Message { return Message{Name: name} }
func ExitCode(code uint32) Message     { return Message{args: arguments{Code: &code}} }

func Retry(code uint32, count uint64, delay time.Duration) Message {
	a := arguments{Code: &code, Count: &count}
	if delay > 0 {
		a.Delay = delay.String()
	}
	return Message{args: a}
}

func ThroughScheduler() Message         { return Message{args: arguments{Scheduler: true}} }
func Unavailable(method string) Message { return Message{args: arguments{Method: method}} }

func Signaled(signals string, timeout time.Duration) Message {
	a := arguments{Signals: signals}
	if timeout > 0 {
		a.Delay = timeout.String()
	}
	return Message{args: a}
}

func (m Message) Text(id uint32) string {
	_, text := m.format(id, i18n.Text())
	return m.prefix(id, text)
}

func (m Message) prefix(id uint32, text string) string {
	if id < 400 && text != "" && m.Name != "" {
		return "[" + m.Name + "] " + text
	}
	return text
}

// Windows Event Viewer and older releases see a complete English message in
// the first insertion. The second one is independent of the writer's locale.
func (m Message) insertions(id uint32) (string, string, error) {
	key, text := m.format(id, i18n.English())
	if key == "" || (id < 400 && m.Name == "") {
		return "", "", errors.New(i18n.Text().EventInvalidRecord)
	}
	data, err := json.Marshal(recordData{V: 1, Key: key, Name: m.Name, Args: &m.args})
	return m.prefix(id, text), string(data), err
}

// Treat the extra insertion as untrusted. Unknown schemas and malformed
// arguments leave the original record and its task filter intact.
func (e *Entry) localize(data string) bool {
	var rec recordData
	d := json.NewDecoder(strings.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&rec) != nil || d.Decode(&struct{}{}) != io.EOF || rec.V != 1 || rec.Key == "" || rec.Args == nil {
		return false
	}
	if e.Scope == "task" && (rec.Name == "" || !strings.HasPrefix(e.Message, "["+rec.Name+"] ")) {
		return false
	}
	if e.Scope == "system" && rec.Name != "" && !strings.Contains(e.Message, rec.Name) {
		return false
	}
	m := Message{Name: rec.Name, args: *rec.Args}
	key, text := m.format(e.ID, i18n.Text())
	if key != rec.Key {
		return false
	}
	// Only explicitly typed Windows errors have system meanings. A target's
	// exit code can have the same number but an unrelated meaning.
	if code := cmp.Or(rec.Args.Win32, rec.Args.HRESULT); code != nil {
		if detail := resultcode.Windows(*code); detail != "" {
			text += " " + detail
		}
	}
	if e.Scope == "task" {
		e.Name = rec.Name
	}
	e.Message = text
	return true
}

// Keys identify variants that share a Windows event ID. Validate the same
// arguments on write and read so neither path can log unrestricted strings.
func (m Message) format(id uint32, t *i18n.Messages) (string, string) {
	a := m.args
	// Only registration events among system events have a task name.
	registration := id >= TaskCreated && id <= TaskDeleted
	if id >= 400 && registration != (m.Name != "") {
		return "", ""
	}
	switch id {
	case Config, Process, Job, Stream, LogWrite, LogRotate, LogCleanup, CLIFailed, GUIFailed:
		return a.failure(id, t)
	case Started, Completed, Stopped:
		if a != (arguments{}) {
			break
		}
		switch id {
		case Started:
			return "started", t.EventStarted
		case Completed:
			return "completed", t.EventCompleted
		case Stopped:
			return "stopped", t.EventStopped
		}
	case Exit:
		if a.Code != nil && a == (arguments{Code: a.Code}) {
			return "exit", fmt.Sprintf(t.EventExit, *a.Code)
		}
	case Restart, RestartLimit:
		if a.Code == nil || a.Count == nil || a != (arguments{Code: a.Code, Count: a.Count, Delay: a.Delay}) {
			break
		}
		if id == RestartLimit && a.Delay == "" {
			return "restart-limit", fmt.Sprintf(t.EventRestartLimit, *a.Count, *a.Code)
		}
		if id == Restart && validDelay(a.Delay) {
			return "restart", fmt.Sprintf(t.EventRestart, *a.Code, *a.Count, a.Delay)
		}
	case GracefulStop, ForcedStop, StopFallback:
		return a.stop(id, t)
	case ProgramStarted, ProgramExited:
		if !a.validProgram() {
			break
		}
		if id == ProgramStarted && *a.Code == 0 {
			return "program-started", fmt.Sprintf(t.EventProgramStarted, a.Version, a.Label, a.PID)
		}
		if id == ProgramExited {
			return "program-exited", fmt.Sprintf(t.EventProgramExited, a.Version, a.Label, a.PID, *a.Code)
		}
	case TaskCreated, TaskUpdated, TaskDeleted:
		if a != (arguments{}) {
			break
		}
		switch id {
		case TaskCreated:
			return "task-created", fmt.Sprintf(t.EventTaskCreated, m.Name)
		case TaskUpdated:
			return "task-updated", fmt.Sprintf(t.EventTaskUpdated, m.Name)
		case TaskDeleted:
			return "task-deleted", fmt.Sprintf(t.EventTaskDeleted, m.Name)
		}
	}
	return "", ""
}

func validDelay(s string) bool {
	d, err := time.ParseDuration(s)
	return err == nil && d > 0 && d.String() == s
}

func (a arguments) stop(id uint32, t *i18n.Messages) (string, string) {
	switch {
	case id == ForcedStop && a == (arguments{}):
		return "forced-stop", t.EventForcedStop
	case id == ForcedStop && a == (arguments{Scheduler: true}):
		return "scheduler-forced-stop", t.EventSchedulerForcedStop
	case id == StopFallback && a == (arguments{Scheduler: true}):
		return "scheduler-fallback", t.EventSchedulerFallback
	case id == StopFallback && a == (arguments{Method: a.Method}):
		switch a.Method {
		case "auto", "ctrl-c", "wm-close":
			return "stop-unavailable", fmt.Sprintf(t.EventStopUnavailable, a.Method)
		}
	case a == (arguments{Signals: a.Signals, Delay: a.Delay}):
		var sent string
		switch a.Signals {
		case "ctrl-c":
			sent = "Ctrl+C"
		case "wm-close":
			sent = "WM_CLOSE"
		case "both":
			sent = t.EventStopBoth
		default:
			return "", ""
		}
		if id == GracefulStop && a.Delay == "" {
			return "graceful-stop", fmt.Sprintf(t.EventGracefulStop, sent)
		}
		if id == StopFallback && validDelay(a.Delay) {
			return "stop-timeout", fmt.Sprintf(t.EventStopTimeout, sent, a.Delay)
		}
	}
	return "", ""
}

func (a arguments) validProgram() bool {
	if a.Code == nil || a.PID <= 0 || a.Version == "" || len(a.Version) > 64 ||
		a != (arguments{Code: a.Code, PID: a.PID, Version: a.Version, Label: a.Label}) {
		return false
	}
	for _, r := range a.Version {
		if !strings.ContainsRune("0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ.-+", r) {
			return false
		}
	}
	switch a.Label {
	case "GUI", "CLI add", "CLI list", "CLI info", "CLI status", "CLI check", "CLI log",
		"CLI copy", "CLI rename", "CLI import", "CLI export", "CLI repair", "CLI stop",
		"CLI restart", "CLI get", "CLI set", "CLI reset", "CLI remove", "CLI start":
		return true
	}
	return false
}

func (a arguments) failure(id uint32, t *i18n.Messages) (string, string) {
	if id == CLIFailed && a == (arguments{}) {
		return "parse-failed", t.EventParseFailure
	}
	logIssue := id == LogWrite || id == LogRotate || id == LogCleanup
	win32, hr := a.Win32, a.HRESULT
	a.Win32, a.HRESULT = nil, nil
	var key, text string
	switch {
	case id < 400 && a == (arguments{Stage: a.Stage}):
		stage := stageText(id, a.Stage, t)
		if stage == "" {
			return "", ""
		}
		key, text = "task-failed", stage
		if !logIssue {
			text = fmt.Sprintf(t.EventTaskFailure, stage)
		}
	case id == GUIFailed && a == (arguments{Operation: a.Operation}):
		op := operationText(a.Operation, t)
		if op == "" {
			return "", ""
		}
		key, text = "gui-failed", fmt.Sprintf(t.EventGUIFailure, op)
	case a.validProgram() && *a.Code == 1 && (id == GUIFailed) == (a.Label == "GUI"):
		key, text = "program-failed", fmt.Sprintf(t.EventProgramFailure, a.Version, a.Label, a.PID)
	default:
		return "", ""
	}
	switch {
	case win32 != nil && hr != nil:
		return "", ""
	case win32 != nil:
		text = fmt.Sprintf(t.EventWindowsFailure, text, *win32)
	case hr != nil:
		text = fmt.Sprintf(t.EventCOMFailure, text, *hr)
	case id < 400 && !logIssue:
		text = fmt.Sprintf(t.EventBackrunFailure, text, 0xE0000000|id)
	}
	return key, text
}
