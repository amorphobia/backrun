package desktop

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/egoist/mygo/ui"
)

type stopChoice struct{ method, label, hint string }

func stopChoices() []stopChoice {
	msg := i18n.Text()
	return []stopChoice{
		{"auto", msg.GUIAuto, msg.GUIAutoHint},
		{"ctrl-c", msg.GUICtrlC, msg.GUICtrlCHint},
		{"wm-close", msg.GUICloseWindows, msg.GUICloseWindowsHint},
		{"force", msg.GUITerminate, msg.GUITerminateHint},
	}
}

func stopLabel(method string) string {
	for _, choice := range stopChoices() {
		if method == choice.method {
			return choice.label
		}
	}
	return method
}

func stopSummary(cfg config.Config) string {
	label := stopLabel(cfg.StopMode())
	if cfg.StopMode() == "force" {
		return label
	}
	return fmt.Sprintf(i18n.Text().GUIWithTimeout, label, retryDuration(cfg.StopDelay()))
}

type stopInput struct {
	method, amount, unit string
}

func newStopInput(cfg config.Config) stopInput {
	d := cfg.StopDelay()
	delay := newLogonDelayInput(d)
	if d%time.Second != 0 {
		// Preserve sub-millisecond precision even for long CLI durations.
		delay.unit = "ms"
		delay.amount = fmt.Sprint(d.Milliseconds())
		if ns := d % time.Millisecond; ns != 0 {
			delay.amount += strings.TrimRight(fmt.Sprintf(".%06d", ns), "0")
		}
	}
	return stopInput{cfg.StopMode(), delay.amount, delay.unit}
}

func (f stopInput) values(original config.Config) (string, string, error) {
	cfg := original
	if f.method != original.StopMode() {
		cfg.StopMethod = f.method
	}
	if strings.Trim(f.amount, "0123456789.") != "" || f.amount == "" {
		return "", "", errors.New(i18n.Text().GUITimeoutPositive)
	}
	cfg.StopTimeout = f.amount + f.unit
	if err := cfg.ValidateStop(); err != nil {
		return "", "", err
	}
	// Do not rewrite an omitted default or an equivalent user-entered value.
	if cfg.StopDelay() == original.StopDelay() {
		cfg.StopTimeout = original.StopTimeout
	}
	return cfg.StopMethod, cfg.StopTimeout, nil
}

func (f *stopInput) view(c *ui.Context, original config.Config) {
	msg := i18n.Text()
	choices := stopChoices()
	options := make([]option, len(choices))
	var hint string
	for i, choice := range choices {
		options[i] = option{choice.method, choice.label}
		if choice.method == f.method {
			hint = choice.hint
		}
	}
	editorField(c, msg.GUIStopMethod, func() {
		selectOption(c, &f.method, options...).Label(msg.GUISelectMethod).Width(160)
		ui.Text(c, hint).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
	})
	force := f.method == "force"
	_, _, err := f.values(original)
	if force && err != nil {
		// A disabled invalid field must not block saving the form.
		saved := newStopInput(original)
		f.amount, f.unit = saved.amount, saved.unit
	}
	editorField(c, msg.GUITimeout, func() {
		ui.TextInput(c, &f.amount).Label(msg.GUITimeoutValue).Width(120).Disabled(force)
		durationUnit(c, &f.unit, true).Label(msg.GUITimeoutUnit).MinWidth(88).Width(88).Disabled(force)
		if !force {
			if err != nil {
				ui.Text(c, msg.GUIInvalidTimeout).FontSize(12).TextColor(c.Theme().Danger).Grow(1)
			} else {
				ui.Text(c, msg.GUITimeoutHint).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1)
			}
		}
	})
}
