// Package eventlog reads and writes Backrun events in the local Application
// channel. It needs neither an installed message resource nor a scheduler.
package eventlog

import (
	"errors"
	"fmt"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const source = "Backrun"

const (
	Config       = 101
	Process      = 102
	Job          = 103
	Stream       = 104
	RestartLimit = 105

	Exit         = 201
	Restart      = 202
	StopFallback = 203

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
		return "错误"
	case "warning":
		return "警告"
	case "info":
		return "信息"
	default:
		return "未知"
	}
}

// ReportEvent uses the classic EVENTLOG_* types, not the level numbers
// returned by the newer Windows Event Log query API.
func eventType(id uint32) uint16 {
	switch id {
	case Exit, Restart, StopFallback:
		return windows.EVENTLOG_WARNING_TYPE
	case Started, Completed, Stopped, GracefulStop, ForcedStop, ProgramStarted, ProgramExited, TaskCreated, TaskUpdated, TaskDeleted:
		return windows.EVENTLOG_INFORMATION_TYPE
	default:
		return windows.EVENTLOG_ERROR_TYPE
	}
}

// FailureText takes a fixed operation label. Wrapped errors can include
// arguments, environment variables, paths or raw XML. Keep only numeric codes.
func FailureText(operation string, err error) string {
	var com interface{ HRESULT() uint32 }
	var errno syscall.Errno
	switch {
	case errors.As(err, &com):
		return fmt.Sprintf("%s失败，HRESULT 0x%08X", operation, com.HRESULT())
	case errors.As(err, &errno):
		return fmt.Sprintf("%s失败，Win32 %d", operation, errno)
	default:
		return operation + "失败"
	}
}

func Write(id uint32, text string) error {
	message, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return err
	}
	h, err := windows.RegisterEventSource(nil, windows.StringToUTF16Ptr(source))
	if err != nil {
		return err
	}
	defer windows.DeregisterEventSource(h)
	return windows.ReportEvent(h, eventType(id), 0, id, 0, 1, 0, &message, nil)
}
