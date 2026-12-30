package instance

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
)

// Field order and normalization are part of the configV1 snapshot format.
// Description and the logon trigger belong to the scheduler, not the process.
var processFields = [...]struct {
	key   string
	label func(*i18n.Messages) string
	value func(config.Config) any
}{
	{"executable", func(m *i18n.Messages) string { return m.AppLabelExecutable }, func(c config.Config) any { return pathKey(c.Executable) }},
	{"arguments", func(m *i18n.Messages) string { return m.AppLabelArguments }, func(c config.Config) any { return c.Arguments }},
	{"working-directory", func(m *i18n.Messages) string { return m.AppLabelDirectory }, func(c config.Config) any { return pathKey(c.Directory()) }},
	{"env", func(m *i18n.Messages) string { return m.AppLabelEnvironment }, func(c config.Config) any { return envKey(c.Environment) }},
	{"stdin", func(m *i18n.Messages) string { return m.AppLabelStdin }, func(c config.Config) any { return streamKey(c.Stdin) }},
	{"stdout", func(m *i18n.Messages) string { return m.AppLabelStdout }, func(c config.Config) any { return streamKey(c.Stdout) }},
	{"stderr", func(m *i18n.Messages) string { return m.AppLabelStderr }, func(c config.Config) any { return streamKey(c.Stderr) }},
	{"restart", func(m *i18n.Messages) string { return m.AppLabelRestart }, func(c config.Config) any { return c.Policy() }},
	{"restart-delay", func(m *i18n.Messages) string { return m.AppLabelDelay }, func(c config.Config) any { return c.Delay() }},
}

func pathKey(path string) string {
	return strings.ToUpper(filepath.Clean(path))
}

func streamKey(path string) string {
	if path == "" || strings.EqualFold(path, "NUL") || strings.EqualFold(path, `\\.\NUL`) {
		return "NUL"
	}
	return pathKey(path)
}

// Compare saved rules, without expanding them in the querying process.
func envKey(rules []config.EnvVar) []config.EnvVar {
	normalized := make([]config.EnvVar, len(rules))
	for i, v := range rules {
		v.Name = config.EnvNameKey(v.Name)
		normalized[i] = v
	}
	slices.SortFunc(normalized, func(a, b config.EnvVar) int { return cmp.Compare(a.Name, b.Name) })
	return normalized
}

// Separate digests keep the mapping size fixed even for large configurations.
// JSON preserves argument boundaries and distinguishes unset from an empty value.
func fingerprints(c config.Config) []byte {
	// A task with no arguments can round-trip through XML as a nil slice.
	if len(c.Arguments) == 0 {
		c.Arguments = nil
	}
	result := make([]byte, 0, len(processFields)*sha256.Size)
	for _, field := range processFields {
		data, err := json.Marshal(field.value(c))
		if err != nil {
			return nil
		}
		sum := sha256.Sum256(data)
		result = append(result, sum[:]...)
	}
	return result
}

// Settings also used for live reporting are kept outside configV1.
type liveSettings struct {
	maxDelay    time.Duration
	limit       uint64
	resetAfter  time.Duration
	stopMethod  string
	stopTimeout time.Duration
	log         logSettings
}

// Keep only the effective policy in the snapshot. Output paths remain hashed
// in configV1 and no log contents or user-supplied size strings are published.
type logSettings struct {
	Timestamp string
	Rotate    string
	Size      int64
	Interval  string
	Keep      uint64
}

func logging(c config.Config) logSettings {
	return logSettings{c.TimestampMode(), c.RotationMode(), c.RotationBytes(), c.RotationInterval(), c.RotationKeep()}
}

func settings(c config.Config) liveSettings {
	return liveSettings{c.MaxDelay(), c.Limit(), c.ResetAfter(), c.StopMode(), c.StopDelay(), logging(c)}
}

// A nil slice means that comparison was unavailable.
// An empty, non-nil slice means that every process setting matches.
func changes(before []byte, live liveSettings, saved config.Config) []string {
	after := fingerprints(saved)
	if len(before) != len(processFields)*sha256.Size || len(after) != len(before) {
		return nil
	}
	keys := []string{}
	for i, field := range processFields {
		start, end := i*sha256.Size, (i+1)*sha256.Size
		if !bytes.Equal(before[start:end], after[start:end]) {
			keys = append(keys, field.key)
		}
	}
	if live.maxDelay != saved.MaxDelay() {
		keys = append(keys, "restart-max-delay")
	}
	if live.limit != saved.Limit() {
		keys = append(keys, "restart-limit")
	}
	if live.resetAfter != saved.ResetAfter() {
		keys = append(keys, "restart-reset-after")
	}
	if live.stopMethod != saved.StopMode() {
		keys = append(keys, "stop-method")
	}
	if live.stopTimeout != saved.StopDelay() {
		keys = append(keys, "stop-timeout")
	}
	if live.log.Timestamp != saved.TimestampMode() {
		keys = append(keys, "log-timestamp")
	}
	if live.log.Rotate != saved.RotationMode() {
		keys = append(keys, "log-rotate")
	}
	if live.log.Size != saved.RotationBytes() {
		keys = append(keys, "log-rotate-size")
	}
	if live.log.Interval != saved.RotationInterval() {
		keys = append(keys, "log-rotate-interval")
	}
	if live.log.Keep != saved.RotationKeep() {
		keys = append(keys, "log-rotate-keep")
	}
	return keys
}

// ChangedKeys compares two saved definitions using the same rules as a live read.
func ChangedKeys(before, after config.Config) []string {
	return changes(fingerprints(before), settings(before), after)
}
