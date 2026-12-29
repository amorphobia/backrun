package config

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/i18n"
)

func invalidAutostartDelay() error { return errors.New(i18n.Text().AppAutoDelayInvalid) }

// The trigger is the only source of truth, including when it is disabled.
func (c Config) NeedsLogonTrigger() bool {
	return c.Autostart || c.AutostartDelay != 0
}

func ParseAutostartDelay(s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 || d%time.Second != 0 {
		return 0, invalidAutostartDelay()
	}
	return d, nil
}

// Scheduler XML can normalize equivalent durations. Present one stable
// spelling in get, JSON and portable XML regardless of the source.
func FormatAutostartDelay(d time.Duration) string {
	return formatDelay(d, "h", "m", "s", "")
}

func formatDelay(d time.Duration, hour, minute, second, sep string) string {
	if d == 0 {
		return "0" + second
	}
	var parts []string
	for _, unit := range []struct {
		size   time.Duration
		suffix string
	}{{time.Hour, hour}, {time.Minute, minute}, {time.Second, second}} {
		if n := d / unit.size; n != 0 {
			parts = append(parts, strconv.FormatInt(int64(n), 10)+unit.suffix)
			d %= unit.size
		}
	}
	return strings.Join(parts, sep)
}

func (c Config) AutostartText() string {
	state, prefix := i18n.Text().AppAutoOff, i18n.Text().AppAutoDelaySaved
	if c.Autostart {
		state, prefix = i18n.Text().AppAutoOn, i18n.Text().AppAutoDelayActive
	}
	if c.AutostartDelay == 0 {
		return state
	}
	return state + prefix + formatDelay(c.AutostartDelay, i18n.Text().AppHoursSuffix, i18n.Text().AppMinutesSuffix, i18n.Text().AppSecondsSuffix, " ")
}
