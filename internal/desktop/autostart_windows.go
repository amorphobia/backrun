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
	amount, unit         string
	lastAmount, lastUnit string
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
	amount := strconv.FormatInt(int64(d/scale), 10)
	return logonDelayInput{amount: amount, unit: unit, lastAmount: amount, lastUnit: unit}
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
		// Keep both parts of the latest valid edit. A disabled field must
		// never leave the user with a validation error they cannot fix.
		if f.amount != f.lastAmount || f.unit != f.lastUnit {
			if _, err := f.duration(); err == nil {
				f.lastAmount, f.lastUnit = f.amount, f.unit
			} else if !*enabled {
				f.amount, f.unit = f.lastAmount, f.lastUnit
			}
		}
		ui.Text(c, msg.GUIDelay).Margin(0, 0, 0, 16).TextColor(c.Theme().TextMuted)
		ui.TextInput(c, &f.amount).Label(msg.GUILogonDelay).Width(104).Disabled(!*enabled).Tooltip(msg.GUILogonDelayHint)
		durationUnit(c, &f.unit, false).Label(msg.GUILogonUnit).Width(88).Disabled(!*enabled)
	})
}
