package supervisor

import (
	"errors"
	"fmt"
	"syscall"
	"time"

	"github.com/amorphobia/backrun/internal/eventlog"
)

// Application-defined failure results, recognizable in LastTaskResult.
const failureBase = 0xE0000000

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

func newEvents(name string) *events {
	return &events{name: name, write: eventlog.Write}
}

// The controller confirms the scheduler state and the supervisor's exit.
func Stopped(name string) {
	newEvents(name).emit(eventlog.Stopped, "已通过 Backrun 停止任务")
}

// SchedulerStop records a stop that bypassed the supervisor.
func SchedulerStop(name string, forced bool) {
	if forced {
		newEvents(name).emit(eventlog.ForcedStop, "已按请求通过任务计划程序强制停止")
	} else {
		newEvents(name).emit(eventlog.StopFallback, "监管器不可用或未响应，已通过任务计划程序强制停止")
	}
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
