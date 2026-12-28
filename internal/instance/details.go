// Package instance reports one live supervisor's current attempt. A snapshot
// contains only metadata and digests, never arguments, environment or output.
package instance

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/version"
)

const (
	Running = "running"
	Handoff = "handoff"
	Waiting = "waiting"

	ConfigApplied = "applied"
	ConfigPending = "pending"
	ConfigUnknown = "unknown"

	VersionSame      = "same"
	VersionDifferent = "different"
	VersionUnknown   = "unknown"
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

	// These fields are computed by the reader against its own copy of
	// the saved task and its own build, never taken from the supervisor.
	ConfigState  string   `json:"configState"`
	ChangedKeys  []string `json:"changedKeys"`
	VersionState string   `json:"versionState"`
}

func (d *Details) ConfigText() string {
	if d == nil {
		return "未知"
	}
	switch d.ConfigState {
	case ConfigApplied:
		return "已生效"
	case ConfigPending:
		var labels []string
		for _, field := range processFields {
			if slices.Contains(d.ChangedKeys, field.key) {
				labels = append(labels, field.label)
			}
		}
		if len(labels) != 0 {
			return "待重启（" + strings.Join(labels, "、") + "）"
		}
		return "待重启"
	}
	return "未知"
}

func currentBuild() Details {
	revision, modified := version.Revision()
	return Details{Version: version.Number, Revision: revision, Modified: modified}
}

func CurrentBuildText() string { return currentBuild().BuildText() }

func (d Details) compareVersion(current Details) string {
	switch {
	case d.Version != current.Version:
		return VersionDifferent
	case d.Revision == "" || current.Revision == "":
		return VersionUnknown
	case d.Revision != current.Revision || d.Modified != current.Modified:
		return VersionDifferent
	case d.Modified:
		// Two builds of uncommitted work can have the same revision.
		return VersionUnknown
	default:
		return VersionSame
	}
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
