package supervisor

import (
	"fmt"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"golang.org/x/sys/windows"
)

// One deadline covers all members, including children left by a launcher.
// If only the console is available, the first signal keeps the entire budget.
func (a *attempt) stopJob(job windows.Handle, c config.Config, log *events) *failure {
	a.stopped = true
	started := time.Now()
	a.live.Stopping()
	method, timeout := c.StopMode(), c.StopDelay()
	deadline := started.Add(timeout)
	var sent string
	var drained, forced bool
	if method == "auto" || method == "ctrl-c" {
		if sendCtrlC(job) {
			sent = "Ctrl+C"
			if method == "auto" {
				drained, forced = a.waitJob(job, started.Add(timeout/2))
			}
		}
	}
	if !drained && !forced && (method == "wm-close" || method == "auto") && time.Now().Before(deadline) {
		if sendWindowClose(job) {
			if sent != "" {
				sent += "、"
			}
			sent += "WM_CLOSE"
		}
	}
	if !drained && !forced && sent != "" {
		drained, forced = a.waitJob(job, deadline)
	}
	if drained {
		log.emit(eventlog.GracefulStop, "发送 "+sent+" 后进程树已退出")
		return nil
	}
	if n, err := activeProcesses(job); err == nil && n == 0 {
		return nil
	}
	switch {
	case method == "force" || forced:
		log.emit(eventlog.ForcedStop, "按请求强制终止进程树")
	case sent == "":
		log.emit(eventlog.StopFallback, "无法发送停止请求（"+method+"），强制终止进程树")
	default:
		log.emit(eventlog.StopFallback, fmt.Sprintf("发送 %s 后等待 %s 超时，强制终止进程树", sent, timeout))
	}
	if err := windows.TerminateJobObject(job, 1); err != nil {
		return &failure{eventlog.Job, "强制终止进程树", err}
	}
	// Termination can be asynchronous. Keep the Job alive until it drains.
	for {
		n, err := activeProcesses(job)
		if err != nil {
			return &failure{eventlog.Job, "确认进程树退出", err}
		}
		if n == 0 {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (a *attempt) waitJob(job windows.Handle, deadline time.Time) (drained, forced bool) {
	for {
		n, err := activeProcesses(job)
		if err == nil && n == 0 {
			return true, false
		}
		left := time.Until(deadline)
		if err != nil || left <= 0 {
			return false, false
		}
		if a.live.WaitForce(min(left, 50*time.Millisecond)) {
			return false, true
		}
	}
}
