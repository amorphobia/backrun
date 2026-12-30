// Package instance reports one live supervisor's current attempt. A snapshot
// contains only metadata and digests, never arguments, environment or output.
package instance

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/version"
)

const (
	Running  = "running"
	Handoff  = "handoff"
	Waiting  = "waiting"
	Stopping = "stopping"

	ConfigApplied = "applied"
	ConfigPending = "pending"
	ConfigUnknown = "unknown"

	VersionSame      = "same"
	VersionDifferent = "different"
	VersionUnknown   = "unknown"
)

// Runtime holds the public fields shared by the supervisor and its readers.
type Runtime struct {
	Phase               string     `json:"phase"`
	SupervisorPID       uint32     `json:"supervisorPid"`
	Version             string     `json:"version"`
	Revision            string     `json:"revision"`
	Modified            bool       `json:"modified"`
	ProcessPID          *uint32    `json:"processPid"`
	StartedAt           time.Time  `json:"startedAt"`
	UptimeSeconds       int64      `json:"uptimeSeconds"`
	RestartCount        uint64     `json:"restartCount"`
	NextRestartAt       *time.Time `json:"nextRestartAt"`
	ConsecutiveRestarts *uint64    `json:"consecutiveRestarts,omitempty"`
	RestartLimit        *uint64    `json:"restartLimit,omitempty"`
	RestartDelay        string     `json:"restartDelay,omitempty"`
	StopMethod          string     `json:"stopMethod,omitempty"`
	StopTimeout         string     `json:"stopTimeout,omitempty"`
}

type Details struct {
	Runtime
	// These fields are computed by the reader against its own copy of
	// the saved task and its own build, never taken from the supervisor.
	ConfigState  string   `json:"configState,omitempty"`
	ChangedKeys  []string `json:"changedKeys"`
	VersionState string   `json:"versionState,omitempty"`
}

func (d *Details) ConsecutiveText() string {
	if d == nil || d.ConsecutiveRestarts == nil || d.RestartLimit == nil {
		return ""
	}
	if *d.RestartLimit == 0 {
		return fmt.Sprintf(i18n.Text().AppConsecutive, *d.ConsecutiveRestarts)
	}
	return fmt.Sprintf(i18n.Text().AppConsecutiveLimit, *d.ConsecutiveRestarts, *d.RestartLimit)
}

func (d *Details) ConfigText() string {
	if d == nil {
		return i18n.Text().AppUnknown
	}
	switch d.ConfigState {
	case ConfigApplied:
		return i18n.Text().AppConfigApplied
	case ConfigPending:
		var labels []string
		for _, field := range processFields {
			if slices.Contains(d.ChangedKeys, field.key) {
				labels = append(labels, field.label(i18n.Text()))
			}
		}
		for _, key := range d.ChangedKeys {
			switch key {
			case "restart-max-delay":
				labels = append(labels, i18n.Text().AppLabelRestartMax)
			case "restart-limit":
				labels = append(labels, i18n.Text().AppLabelRestartLimit)
			case "restart-reset-after":
				labels = append(labels, i18n.Text().AppLabelStable)
			case "stop-method":
				labels = append(labels, i18n.Text().AppLabelStopMethod)
			case "stop-timeout":
				labels = append(labels, i18n.Text().AppLabelStopTimeout)
			case "log-timestamp":
				labels = append(labels, i18n.Text().AppLabelLogTimestamp)
			case "log-rotate":
				labels = append(labels, i18n.Text().AppLabelLogRotate)
			case "log-rotate-size":
				labels = append(labels, i18n.Text().AppLabelLogRotateSize)
			case "log-rotate-interval":
				labels = append(labels, i18n.Text().AppLabelLogRotateInterval)
			case "log-rotate-keep":
				labels = append(labels, i18n.Text().AppLabelLogRotateKeep)
			}
		}
		if len(labels) != 0 {
			return fmt.Sprintf(i18n.Text().AppConfigPendingKeys, strings.Join(labels, i18n.Text().AppSeparator))
		}
		return i18n.Text().AppConfigPending
	}
	return i18n.Text().AppUnknown
}

func currentBuild() Runtime {
	revision, modified := version.Revision()
	return Runtime{Version: version.Number, Revision: revision, Modified: modified}
}

func CurrentBuildText() string { return currentBuild().BuildText() }

func (d Runtime) compareMetadata(current Runtime) string {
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
		return i18n.Text().AppPhaseRunning
	case Handoff:
		return i18n.Text().AppPhaseHandoff
	case Waiting:
		return i18n.Text().AppPhaseWaiting
	case Stopping:
		return i18n.Text().AppPhaseStopping
	}
	return i18n.Text().AppUnknown
}

func (d Runtime) BuildText() string {
	revision := d.Revision
	if revision == "" {
		revision = i18n.Text().AppRevisionUnknown
	} else if len(revision) > 7 {
		revision = revision[:7]
	}
	if d.Revision != "" && d.Modified {
		revision += "-dirty"
	}
	return fmt.Sprintf("%s (%s)", d.Version, revision)
}

func (d Details) UptimeText() string {
	seconds := d.UptimeSeconds
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}
