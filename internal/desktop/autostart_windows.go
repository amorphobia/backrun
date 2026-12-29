package desktop

import (
	"errors"
	"strconv"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/egoist/mygo/ui"
)

type logonDelayInput struct {
	amount, unit string
}

// Use the largest exact unit, so opening and saving a mixed duration such
// as 1m30s (90 seconds) never rounds it or changes the task.
func newLogonDelayInput(d time.Duration) logonDelayInput {
	unit, scale := "s", time.Second
	switch {
	case d > 0 && d%time.Hour == 0:
		unit, scale = "h", time.Hour
	case d > 0 && d%time.Minute == 0:
		unit, scale = "m", time.Minute
	}
	return logonDelayInput{strconv.FormatInt(int64(d/scale), 10), unit}
}

func (f logonDelayInput) duration() (time.Duration, error) {
	if _, err := strconv.ParseUint(f.amount, 10, 64); err != nil {
		return 0, errors.New(i18n.Text().GUILogonDelayInvalid)
	}
	d, err := config.ParseAutostartDelay(f.amount + f.unit)
	if err != nil {
		return 0, errors.New(i18n.Text().GUILogonDelayOverflow)
	}
	return d, nil
}

func durationUnit(c *ui.Context, unit *string, milliseconds bool) ui.Element {
	msg := i18n.Text()
	units := []option{{"ms", msg.GUIMilliseconds}, {"s", msg.GUISeconds}, {"m", msg.GUIMinutes}, {"h", msg.GUIHours}}
	if !milliseconds {
		units = units[1:]
	}
	return selectOption(c, unit, units...)
}

func (f *logonDelayInput) view(c *ui.Context, enabled *bool) {
	msg := i18n.Text()
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		ui.Checkbox(c, enabled, msg.GUIStartAtLogon).Tooltip(msg.GUIStartAtLogonHint)
		ui.Text(c, msg.GUIDelay).Margin(0, 0, 0, 16).TextColor(c.Theme().TextMuted)
		ui.TextInput(c, &f.amount).Label(msg.GUILogonDelay).Width(104).Disabled(!*enabled).Tooltip(msg.GUILogonDelayHint)
		durationUnit(c, &f.unit, false).Label(msg.GUILogonUnit).Width(88).Disabled(!*enabled)
	})
}
