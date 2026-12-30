package desktop

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo/ui"
)

func timestampOptions() []option {
	msg := i18n.Text()
	return []option{{"off", msg.AppAutoOff}, {"stdout", msg.GUIStdout}, {"stderr", msg.GUIStderr}, {"both", msg.GUILogBoth}}
}

func rotationOptions() []option {
	msg := i18n.Text()
	return []option{{"off", msg.AppAutoOff}, {"startup", msg.GUILogStartup}, {"online", msg.GUILogOnline}}
}

func intervalOptions() []option {
	msg := i18n.Text()
	return []option{
		{"off", msg.AppAutoOff}, {"hourly", msg.GUILogHourly}, {"daily", msg.GUILogDaily},
		{"weekly", msg.GUILogWeekly}, {"monthly", msg.GUILogMonthly},
	}
}

type logInput struct {
	timestamp, mode, amount, unit, interval, keep string
}

func newLogInput(cfg config.Config) logInput {
	// Show an exact integer, including for byte counts entered via the CLI.
	n, unit := cfg.RotationBytes(), "B"
	for _, larger := range []string{"KiB", "MiB", "GiB"} {
		if n == 0 || n%1024 != 0 {
			break
		}
		n, unit = n/1024, larger
	}
	return logInput{
		timestamp: cfg.TimestampMode(), mode: cfg.RotationMode(),
		amount: strconv.FormatInt(n, 10), unit: unit,
		interval: cfg.RotationInterval(), keep: strconv.FormatUint(cfg.RotationKeep(), 10),
	}
}

func (f logInput) size() (string, error) {
	// The unit is selected separately. A partial suffix in the amount must
	// never turn a value such as "10Ki" plus "B" into a valid size.
	if strings.Trim(f.amount, "0123456789") != "" {
		return "", errors.New(i18n.Text().AppLogRotateSizeInvalid)
	}
	size := f.amount + f.unit
	if f.amount == "0" {
		size = "0"
	}
	_, err := config.ParseLogSize(size)
	return size, err
}

func (f logInput) apply(cfg *config.Config, original config.Config) error {
	size, err := f.size()
	if err != nil {
		return err
	}
	if f.keep == "" {
		return errors.New(i18n.Text().AppLogRotateKeepInvalid)
	}
	cfg.LogTimestamp, cfg.LogRotate = f.timestamp, f.mode
	cfg.LogRotateSize, cfg.LogRotateInterval, cfg.LogRotateKeep = size, f.interval, f.keep
	if err := cfg.ValidateLog(); err != nil {
		return err
	}
	// Preserve omitted defaults and the original spelling of equivalent sizes.
	if f.timestamp == original.TimestampMode() {
		cfg.LogTimestamp = original.LogTimestamp
	}
	if f.mode == original.RotationMode() {
		cfg.LogRotate = original.LogRotate
	}
	if cfg.RotationBytes() == original.RotationBytes() {
		cfg.LogRotateSize = original.LogRotateSize
	}
	if f.interval == original.RotationInterval() {
		cfg.LogRotateInterval = original.LogRotateInterval
	}
	if cfg.RotationKeep() == original.RotationKeep() {
		cfg.LogRotateKeep = original.LogRotateKeep
	}
	return nil
}

func (f *logInput) view(c *ui.Context, original, draft config.Config) {
	msg := i18n.Text()
	const width = 208
	hint := func(text string) {
		ui.Text(c, text).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
	}
	editorField(c, msg.AppLabelLogTimestamp, func() {
		selectOption(c, &f.timestamp, timestampOptions()...).Label(msg.GUILogSelectTimestamp).Width(width).Shrink(0)
		hint(msg.GUILogTimestampHint)
	})
	editorField(c, msg.AppLabelLogRotate, func() {
		selectOption(c, &f.mode, rotationOptions()...).Label(msg.GUILogSelectMode).Width(width).Shrink(0)
	})
	off := f.mode == "off"
	if off {
		// Keep valid thresholds, but never leave an invalid value locked in a disabled input.
		if _, err := f.size(); err != nil {
			saved := newLogInput(original)
			f.amount, f.unit = saved.amount, saved.unit
		}
		if _, err := strconv.ParseUint(f.keep, 10, 64); err != nil {
			f.keep = newLogInput(original).keep
		}
	}
	editorField(c, msg.AppLabelLogRotateSize, func() {
		ui.TextInput(c, &f.amount).Label(fmt.Sprintf(msg.GUIInputLabel, msg.AppLabelLogRotateSize)).Width(112).Shrink(0).Disabled(off)
		ui.Select(c, &f.unit, []string{"B", "KiB", "MiB", "GiB"}).Label(msg.GUILogSizeUnit).MinWidth(88).Width(88).Shrink(0).Disabled(off)
		hint(msg.GUILogSizeHint)
	})
	editorField(c, msg.AppLabelLogRotateInterval, func() {
		selectOption(c, &f.interval, intervalOptions()...).Label(msg.GUILogSelectInterval).Width(width).Shrink(0).Disabled(off)
		hint(msg.GUILogIntervalHint)
	})
	editorField(c, msg.AppLabelLogRotateKeep, func() {
		ui.TextInput(c, &f.keep).Label(fmt.Sprintf(msg.GUIInputLabel, msg.AppLabelLogRotateKeep)).Width(width).Shrink(0).Disabled(off)
		hint(msg.GUILogKeepHint)
	})
	if err := f.apply(&draft, original); err != nil {
		ui.Text(c, err.Error()).FillWidth().FontSize(12).TextColor(c.Theme().Danger)
	} else {
		editorHint(c, msg.GUILogRotateHint)
	}
}

func (m *manager) logSettings(c *ui.Context, task scheduler.Task) {
	msg := i18n.Text()
	f := newLogInput(task.Config)
	property(c, msg.AppLabelLogTimestamp, optionLabel(f.timestamp, timestampOptions()))
	property(c, msg.AppLabelLogRotate, optionLabel(f.mode, rotationOptions()))
	if f.mode != "off" {
		size := f.amount + " " + f.unit
		if f.amount == "0" {
			size = msg.AppAutoOff
		}
		if f.keep == "0" {
			f.keep = msg.GUIUnlimited
		}
		property(c, msg.AppLabelLogRotateSize, size)
		property(c, msg.AppLabelLogRotateInterval, optionLabel(f.interval, intervalOptions()))
		property(c, msg.AppLabelLogRotateKeep, f.keep)
	}
	if m.restartPending(task) && slices.ContainsFunc(m.instances[task.Name].ChangedKeys, func(k string) bool {
		return strings.HasPrefix(k, "log-")
	}) {
		ui.Text(c, msg.GUILogPending).FillWidth().TextColor(c.Theme().Warning).FontSize(12).Padding(0, 0, 5, labelWidth(c, 82)+8)
	}
}
