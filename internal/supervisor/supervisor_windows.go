// Package supervisor runs a single Task Scheduler instance. Each attempt
// gets a fresh Job and a fresh set of standard streams.
package supervisor

import (
	"fmt"
	"time"

	"github.com/amorphobia/backrun/internal/config"
)

// Run returns the initial process's exit code after its entire Job drains.
func Run(name string, c config.Config, beforeRetry func() error) uint32 {
	return run(c, &events{name: name, write: writeEvent}, beforeRetry)
}

// ConfigError reports failures that occur before the supervisor can start.
func ConfigError(name string, err error) uint32 {
	log := &events{name: name, write: writeEvent}
	return log.fail(&failure{eventConfig, "读取或校验任务配置", err})
}

func shouldRestart(policy string, code uint32) bool {
	return policy == "always" || (policy == "on-failure" && code != 0)
}

func run(c config.Config, log *events, beforeRetry func() error) uint32 {
	env, err := taskEnvironment(c.Environment)
	if err != nil {
		return log.fail(&failure{eventConfig, "准备目标进程环境", err})
	}
	for {
		code, failed := runOnce(c, env)
		if failed != nil {
			return log.fail(failed)
		}
		if code != 0 {
			log.emit(eventExit, fmt.Sprintf("首进程异常退出，退出码 %d", code))
		}
		if !shouldRestart(c.Policy(), code) {
			return code
		}
		delay := c.Delay()
		log.emit(eventRestart, fmt.Sprintf("首进程退出码 %d，计划在 %s 后重启", code, delay))
		// Task Scheduler stops this process itself. The delay is entirely
		// local to it, so no scheduled wakeup survives a manual stop.
		time.Sleep(delay)
		if err := beforeRetry(); err != nil {
			return log.fail(&failure{eventConfig, "等待重启许可", err})
		}
	}
}
