package supervisor

import (
	"sync"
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
	mu    sync.Mutex
	name  string
	write func(uint32, eventlog.Message) error
	last  map[uint32]time.Time
}

func newEvents(name string) *events {
	return &events{name: name, write: eventlog.Write}
}

// The controller confirms the scheduler state and the supervisor's exit.
func Stopped(name string) {
	newEvents(name).emit(eventlog.Stopped, eventlog.Message{})
}

// SchedulerStop records a stop that bypassed the supervisor.
func SchedulerStop(name string, forced bool) {
	if forced {
		newEvents(name).emit(eventlog.ForcedStop, eventlog.ThroughScheduler())
	} else {
		newEvents(name).emit(eventlog.StopFallback, eventlog.ThroughScheduler())
	}
}

func (e *events) fail(f *failure) uint32 {
	e.emit(f.id, eventlog.Failure(f.stage, f.err))
	return uint32(failureBase) | f.id
}

func (e *events) emit(id uint32, msg eventlog.Message) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.last == nil {
		e.last = make(map[uint32]time.Time)
	}
	now := time.Now()
	if now.Sub(e.last[id]) < time.Minute {
		return
	}
	e.last[id] = now
	// A denied or unavailable Application log cannot change task results.
	msg.Name = e.name
	_ = e.write(id, msg)
}
