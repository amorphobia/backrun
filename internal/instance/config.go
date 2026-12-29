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
)

// Field order and normalization are part of the configV1 snapshot format.
// Description and the logon trigger belong to the scheduler, not the process.
var processFields = [...]struct {
	key, label string
	value      func(config.Config) any
}{
	{"executable", "目标程序", func(c config.Config) any { return pathKey(c.Executable) }},
	{"arguments", "启动参数", func(c config.Config) any { return c.Arguments }},
	{"working-directory", "工作目录", func(c config.Config) any { return pathKey(c.Directory()) }},
	{"env", "环境变量", func(c config.Config) any { return envKey(c.Environment) }},
	{"stdin", "标准输入", func(c config.Config) any { return streamKey(c.Stdin) }},
	{"stdout", "标准输出", func(c config.Config) any { return streamKey(c.Stdout) }},
	{"stderr", "标准错误", func(c config.Config) any { return streamKey(c.Stderr) }},
	{"restart", "重启策略", func(c config.Config) any { return c.Policy() }},
	{"restart-delay", "重启延迟", func(c config.Config) any { return c.Delay() }},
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
}

func settings(c config.Config) liveSettings {
	return liveSettings{c.MaxDelay(), c.Limit(), c.ResetAfter(), c.StopMode(), c.StopDelay()}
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
	return keys
}

// ChangedKeys compares two saved definitions using the same rules as a live read.
func ChangedKeys(before, after config.Config) []string {
	return changes(fingerprints(before), settings(before), after)
}
