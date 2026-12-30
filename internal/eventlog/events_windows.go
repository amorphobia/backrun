// Package eventlog reads and writes Backrun events in the local Application
// channel. It needs neither an installed message resource nor a scheduler.
package eventlog

import (
	"time"

	"github.com/amorphobia/backrun/internal/i18n"
	"golang.org/x/sys/windows"
)

const source = "Backrun"

const (
	Config       = 101
	Process      = 102
	Job          = 103
	Stream       = 104
	RestartLimit = 105
	LogWrite     = 106

	Exit         = 201
	Restart      = 202
	StopFallback = 203
	LogRotate    = 204
	LogCleanup   = 205

	Started      = 301
	Completed    = 302
	Stopped      = 303
	GracefulStop = 304
	ForcedStop   = 305

	// IDs 400–599 belong to Backrun itself. Task names, including
	// "Backrun" and "system", remain ordinary task names.
	ProgramStarted = 401
	ProgramExited  = 402
	TaskCreated    = 403
	TaskUpdated    = 404
	TaskDeleted    = 405

	CLIFailed = 501
	GUIFailed = 502
)

type Entry struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	ID      uint32    `json:"id"`
	Scope   string    `json:"scope"`
	Name    string    `json:"name"`
	Message string    `json:"message"`
}

func (e Entry) LevelText() string {
	switch e.Level {
	case "error":
		return i18n.Text().EventLevelError
	case "warning":
		return i18n.Text().EventLevelWarning
	case "info":
		return i18n.Text().EventLevelInfo
	default:
		return i18n.Text().EventLevelUnknown
	}
}

// ReportEvent uses the classic EVENTLOG_* types, not the level numbers
// returned by the newer Windows Event Log query API.
func eventType(id uint32) uint16 {
	switch id {
	case Exit, Restart, StopFallback, LogRotate, LogCleanup:
		return windows.EVENTLOG_WARNING_TYPE
	case Started, Completed, Stopped, GracefulStop, ForcedStop, ProgramStarted, ProgramExited, TaskCreated, TaskUpdated, TaskDeleted:
		return windows.EVENTLOG_INFORMATION_TYPE
	default:
		return windows.EVENTLOG_ERROR_TYPE
	}
}

func Write(id uint32, message Message) error {
	text, data, err := message.insertions(id)
	if err != nil {
		return err
	}
	var insertions [2]*uint16
	insertions[0], err = windows.UTF16PtrFromString(text)
	if err != nil {
		return err
	}
	insertions[1], err = windows.UTF16PtrFromString(data)
	if err != nil {
		return err
	}
	h, err := windows.RegisterEventSource(nil, windows.StringToUTF16Ptr(source))
	if err != nil {
		return err
	}
	defer windows.DeregisterEventSource(h)
	return windows.ReportEvent(h, eventType(id), 0, id, 0, 2, 0, &insertions[0], nil)
}
