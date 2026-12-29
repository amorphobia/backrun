// Package supervisor runs a single Task Scheduler instance. Each attempt
// gets a fresh Job and a fresh set of standard streams.
package supervisor

import (
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/instance"
	"golang.org/x/sys/windows"
)

// RetryGuard serializes a retry with manual stop through process creation
// and publication of the new running snapshot.
type RetryGuard func(stop windows.Handle) (release func(), err error)

// Run returns the initial process's exit code after its entire Job drains.
func Run(name string, c config.Config, guard RetryGuard) uint32 {
	live := instance.Publish(name, c)
	defer live.Close()
	return run(c, newEvents(name), live, guard)
}

// ConfigError reports failures that occur before the supervisor can start.
func ConfigError(name string, err error) uint32 {
	return newEvents(name).fail(&failure{eventlog.Config, "config", err})
}

func shouldRestart(policy string, code uint32) bool {
	return policy == "always" || (policy == "on-failure" && code != 0)
}

// Restart decisions must also work when shared memory is unavailable.
// Measure from the successful launch until the entire Job has drained.
type attempt struct {
	live        *instance.Publisher
	guard       RetryGuard
	started     time.Time
	consecutive uint64
	stopped     bool
}

func (a *attempt) nextDelay(c config.Config, ended time.Time) (time.Duration, bool) {
	if ended.Sub(a.started) >= c.ResetAfter() {
		a.consecutive = 0
	}
	if limit := c.Limit(); limit > 0 && a.consecutive >= limit {
		return 0, false
	}
	return c.RetryDelay(a.consecutive), true
}

func run(c config.Config, log *events, live *instance.Publisher, guard RetryGuard) uint32 {
	env, err := taskEnvironment(c.Environment)
	if err != nil {
		return log.fail(&failure{eventlog.Config, "environment", err})
	}
	round := attempt{live: live, guard: guard}
	for {
		if live.WaitStop(0) {
			return 0
		}
		code, failed := runOnce(c, env, log, &round)
		ended := time.Now()
		if failed != nil {
			return log.fail(failed)
		}
		if round.stopped || live.WaitStop(0) {
			return 0
		}
		if code != 0 {
			log.emit(eventlog.Exit, eventlog.ExitCode(code))
		} else {
			log.emit(eventlog.Completed, eventlog.Message{})
		}
		if !shouldRestart(c.Policy(), code) {
			return code
		}
		delay, allowed := round.nextDelay(c, ended)
		if !allowed {
			log.emit(eventlog.RestartLimit, eventlog.Retry(code, c.Limit(), 0))
			return code
		}
		log.emit(eventlog.Restart, eventlog.Retry(code, round.consecutive, delay))
		live.WaitingUntil(ended, delay, round.consecutive)
		if live.WaitStop(time.Until(ended.Add(delay))) {
			return 0
		}
		round.consecutive++
	}
}
