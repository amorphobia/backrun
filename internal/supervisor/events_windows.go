package supervisor

import (
	"errors"
	"fmt"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const (
	eventConfig  = 101
	eventProcess = 102
	eventJob     = 103
	eventStream  = 104
	eventExit    = 201
	eventRestart = 202

	// Application-defined failure results, recognizable in LastTaskResult.
	failureBase = 0xE0000000
)

type failure struct {
	id    uint32
	stage string
	err   error
}

type events struct {
	name  string
	write func(uint32, string) error
	last  map[uint32]time.Time
}

func (e *events) fail(f *failure) uint32 {
	result := uint32(failureBase) | f.id
	// Do not format arbitrary wrapped errors. They can contain paths,
	// serialized task data or command-line arguments.
	var errno syscall.Errno
	var com interface{ HRESULT() uint32 }
	msg := fmt.Sprintf("Backrun 0x%08X，请检查任务定义和配置", result)
	switch {
	case errors.As(f.err, &com):
		msg = fmt.Sprintf("HRESULT 0x%08X，请检查计划任务及其访问权限", com.HRESULT())
	case errors.As(f.err, &errno):
		msg = fmt.Sprintf("Win32 %d，%s", errno, errno.Error())
	}
	e.emit(f.id, f.stage+" 失败，"+msg)
	return result
}

func (e *events) emit(id uint32, msg string) {
	if e.last == nil {
		e.last = make(map[uint32]time.Time)
	}
	now := time.Now()
	if now.Sub(e.last[id]) < time.Minute {
		return
	}
	e.last[id] = now
	// A denied or unavailable Application log cannot change task results.
	_ = e.write(id, "["+e.name+"] "+msg)
}

func writeEvent(id uint32, msg string) error {
	text, err := windows.UTF16PtrFromString(msg)
	if err != nil {
		return err
	}
	h, err := windows.RegisterEventSource(nil, windows.StringToUTF16Ptr("Backrun"))
	if err != nil {
		return err
	}
	defer windows.DeregisterEventSource(h)
	kind := uint16(windows.EVENTLOG_ERROR_TYPE)
	if id == eventExit || id == eventRestart {
		kind = windows.EVENTLOG_WARNING_TYPE
	}
	return windows.ReportEvent(h, kind, 0, id, 0, 1, 0, &text, nil)
}
