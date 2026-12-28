// Package supervisor runs a single Task Scheduler instance. Each attempt
// gets a fresh Job and a fresh set of standard streams.
package supervisor

import (
	"fmt"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/instance"
)

// Run returns the initial process's exit code after its entire Job drains.
func Run(name string, c config.Config, beforeRetry func() error) uint32 {
	live := instance.Publish(name, c)
	defer live.Close()
	return run(c, newEvents(name), live, beforeRetry)
}

// ConfigError reports failures that occur before the supervisor can start.
func ConfigError(name string, err error) uint32 {
	return newEvents(name).fail(&failure{eventlog.Config, "读取或校验任务配置", err})
}

func shouldRestart(policy string, code uint32) bool {
	return policy == "always" || (policy == "on-failure" && code != 0)
}

// Restart decisions must also work when shared memory is unavailable.
// Measure from the successful launch until the entire Job has drained.
type attempt struct {
	live        *instance.Publisher
	started     time.Time
	consecutive uint64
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

func run(c config.Config, log *events, live *instance.Publisher, beforeRetry func() error) uint32 {
	env, err := taskEnvironment(c.Environment)
	if err != nil {
		return log.fail(&failure{eventlog.Config, "准备目标进程环境", err})
	}
	round := attempt{live: live}
	for {
		code, failed := runOnce(c, env, log, &round)
		ended := time.Now()
		if failed != nil {
			return log.fail(failed)
		}
		if code != 0 {
			log.emit(eventlog.Exit, fmt.Sprintf("首进程异常退出，退出码 %d", code))
		} else {
			log.emit(eventlog.Completed, "进程树已结束，首进程正常退出，退出码 0")
		}
		if !shouldRestart(c.Policy(), code) {
			return code
		}
		delay, allowed := round.nextDelay(c, ended)
		if !allowed {
			log.emit(eventlog.RestartLimit, fmt.Sprintf("已达到连续重启上限 %d 次，停止重试，首进程退出码 %d", c.Limit(), code))
			return code
		}
		log.emit(eventlog.Restart, fmt.Sprintf("首进程退出码 %d，已连续重启 %d 次，计划在 %s 后重启", code, round.consecutive, delay))
		// Task Scheduler stops this process itself. The delay is entirely
		// local to it, so no scheduled wakeup survives a manual stop.
		live.WaitingUntil(ended, delay, round.consecutive)
		time.Sleep(time.Until(ended.Add(delay)))
		if err := beforeRetry(); err != nil {
			return log.fail(&failure{eventlog.Config, "等待重启许可", err})
		}
		round.consecutive++
	}
}
