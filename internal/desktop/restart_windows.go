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

// The draft always holds the value that will be saved. Toggling back
// restores the user's input, including an explicitly saved limit of zero.
type restartToggle struct {
	enabled bool
	other   string
}

func newRestartToggle(enabled bool, initial string) restartToggle {
	if enabled {
		initial = ""
	}
	return restartToggle{enabled, initial}
}

func (t *restartToggle) field(c *ui.Context, label, caption, off string, value *string) {
	editorField(c, label, func() {
		ui.TextInput(c, value).Label(fmt.Sprintf(i18n.Text().GUIInputLabel, label)).Placeholder(off).Width(120).Disabled(!t.enabled)
		if ui.Checkbox(c, &t.enabled, caption).Changed() {
			*value, t.other = t.other, *value
		}
	})
}

func (e *taskEditor) validateRestart() error {
	if e.backoff.enabled && e.draft.RestartMaxDelay == "" {
		return errors.New(i18n.Text().GUIBackoffRequired)
	}
	if e.limited.enabled && e.draft.Limit() == 0 {
		return errors.New(i18n.Text().GUILimitInvalid)
	}
	return e.draft.ValidateRestart()
}

func (e *taskEditor) restart(c *ui.Context) {
	msg := i18n.Text()
	never := "never"
	if e.original.Restart == "" {
		never = "" // Preserve an omitted default after switching back.
	}
	editorField(c, msg.GUIAutoRestart, func() {
		ui.RadioGroup(c, func() {
			ui.Radio(c, &e.draft.Restart, never, msg.GUINever)
			ui.Radio(c, &e.draft.Restart, "on-failure", msg.GUIOnFailure)
			ui.Radio(c, &e.draft.Restart, "always", msg.GUIAlways)
		}).Row().Gap(18).Label(msg.GUIAutoRestart)
	})
	editorField(c, msg.GUIInitialDelay, func() {
		ui.TextInput(c, &e.draft.RestartDelay).Label(fmt.Sprintf(msg.GUIInputLabel, msg.GUIInitialDelay)).Placeholder("5s").Width(120)
		ui.Text(c, msg.GUIDelayExample).Grow(1).TextColor(c.Theme().TextMuted)
	})
	e.backoff.field(c, msg.GUIMaxDelay, msg.GUIBackoff, msg.GUIFixedDelay, &e.draft.RestartMaxDelay)
	e.limited.field(c, msg.GUILimit, msg.GUILimitRetries, msg.GUIUnlimited, &e.draft.RestartLimit)
	editorField(c, msg.GUIResetAfter, func() {
		ui.TextInput(c, &e.draft.RestartResetAfter).Label(msg.GUIStableTime).Placeholder("1m").Width(120)
		ui.Text(c, msg.GUIStableHint).Grow(1).TextColor(c.Theme().TextMuted)
	})
	ui.Divider(c)
	editorField(c, msg.GUIIntervals, func() {
		if err := e.validateRestart(); err != nil {
			ui.Text(c, err.Error()).Grow(1).MinWidth(0).TextColor(c.Theme().Danger)
			return
		}
		ui.Text(c, retryPreview(e.draft)).Grow(1).MinWidth(0)
	})
	if e.limited.enabled {
		editorHint(c, msg.GUILimitHint)
	}
	editorHint(c, msg.GUIRestartHint)
}

func retryDuration(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return d.String()
}

func retryPreview(cfg config.Config) string {
	msg := i18n.Text()
	if cfg.Policy() == "never" {
		return msg.GUINoRestart
	}
	limit := cfg.Limit()
	if cfg.RetryDelay(0) == cfg.RetryDelay(1) {
		text := fmt.Sprintf(msg.GUIFixedInterval, retryDuration(cfg.Delay()))
		if limit > 0 {
			text = fmt.Sprintf(msg.GUIMaxConsecutive, text, limit)
		}
		return text
	}
	var parts []string
	for i := uint64(0); ; i++ {
		delay := cfg.RetryDelay(i)
		parts = append(parts, retryDuration(delay))
		if i+1 == limit {
			break
		}
		if len(parts) == 5 || (limit == 0 && delay == cfg.MaxDelay()) {
			parts = append(parts, "…")
			break
		}
	}
	return strings.Join(parts, " → ")
}

func restartSummary(cfg config.Config) string {
	msg := i18n.Text()
	if cfg.Policy() == "never" {
		return msg.GUINever
	}
	text := msg.GUIOnFailure
	if cfg.Policy() == "always" {
		text = msg.GUIAlways
	}
	if cfg.MaxDelay() == 0 {
		text = fmt.Sprintf(msg.GUIDelayed, text, retryDuration(cfg.Delay()))
	} else {
		text = fmt.Sprintf(msg.GUIWithBackoff, text, retryDuration(cfg.Delay()), retryDuration(cfg.MaxDelay()))
	}
	if n := cfg.Limit(); n > 0 {
		text = fmt.Sprintf(msg.GUIWithLimit, text, n)
	}
	if cfg.MaxDelay() > 0 || cfg.Limit() > 0 || cfg.RestartResetAfter != "" {
		text = fmt.Sprintf(msg.GUIWithReset, text, retryDuration(cfg.ResetAfter()))
	}
	return text
}
