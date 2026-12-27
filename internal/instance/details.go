// Package instance reports one live supervisor's current attempt. A snapshot
// contains no task configuration, arguments, environment or output.
package instance

import (
	"fmt"
	"time"
)

const (
	Running = "running"
	Handoff = "handoff"
	Waiting = "waiting"
)

type Details struct {
	Phase         string     `json:"phase"`
	SupervisorPID uint32     `json:"supervisorPid"`
	Version       string     `json:"version"`
	Revision      string     `json:"revision"`
	Modified      bool       `json:"modified"`
	ProcessPID    *uint32    `json:"processPid"`
	StartedAt     time.Time  `json:"startedAt"`
	UptimeSeconds int64      `json:"uptimeSeconds"`
	RestartCount  uint64     `json:"restartCount"`
	NextRestartAt *time.Time `json:"nextRestartAt"`
}

func (d Details) PhaseText() string {
	switch d.Phase {
	case Running:
		return "首进程运行中"
	case Handoff:
		return "后继进程运行中"
	case Waiting:
		return "等待自动重启"
	}
	return "未知"
}

func (d Details) BuildText() string {
	revision := d.Revision
	if revision == "" {
		revision = "提交未知"
	} else if len(revision) > 7 {
		revision = revision[:7]
	}
	if d.Modified {
		revision += "，构建时有未提交的改动"
	}
	return fmt.Sprintf("%s (%s)", d.Version, revision)
}

func (d Details) UptimeText() string {
	seconds := d.UptimeSeconds
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}
