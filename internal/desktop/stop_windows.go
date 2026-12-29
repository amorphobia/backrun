package desktop

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/egoist/mygo/ui"
)

var stopChoices = [...]struct{ method, label, hint string }{
	{"auto", "自动", "先尝试 Ctrl+C，再关闭窗口。两步平分超时。"},
	{"ctrl-c", "发送 Ctrl+C", "向任务的独立控制台发送 Ctrl+C。"},
	{"wm-close", "关闭窗口", "向任务的窗口发送 WM_CLOSE。"},
	{"force", "直接终止", "立即终止进程树，保留超时设置。"},
}

func stopLabel(method string) string {
	for _, choice := range stopChoices {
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
	return label + "，超时 " + retryDuration(cfg.StopDelay())
}

type stopInput struct {
	method, amount, unit string
}

func newStopInput(cfg config.Config) stopInput {
	d := cfg.StopDelay()
	delay := newLogonDelayInput(d)
	if d%time.Second != 0 {
		// Preserve sub-millisecond precision even for long CLI durations.
		delay.unit = "毫秒"
		delay.amount = fmt.Sprint(d.Milliseconds())
		if ns := d % time.Millisecond; ns != 0 {
			delay.amount += strings.TrimRight(fmt.Sprintf(".%06d", ns), "0")
		}
	}
	return stopInput{stopLabel(cfg.StopMode()), delay.amount, delay.unit}
}

func (f stopInput) values(original config.Config) (string, string, error) {
	cfg := original
	for _, choice := range stopChoices {
		if choice.label == f.method && choice.method != original.StopMode() {
			cfg.StopMethod = choice.method
		}
	}
	suffix := map[string]string{"毫秒": "ms", "秒": "s", "分钟": "m", "小时": "h"}[f.unit]
	if strings.Trim(f.amount, "0123456789.") != "" || f.amount == "" {
		return "", "", errors.New("停止超时须填写正数")
	}
	cfg.StopTimeout = f.amount + suffix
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
	labels := make([]string, len(stopChoices))
	var hint string
	for i, choice := range stopChoices {
		labels[i] = choice.label
		if choice.label == f.method {
			hint = choice.hint
		}
	}
	force := f.method == stopLabel("force")
	editorField(c, "停止方式", func() {
		ui.Select(c, &f.method, labels).Label("选择停止方式").Width(160)
		ui.Text(c, hint).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
	})
	_, _, err := f.values(original)
	if force && err != nil {
		// A disabled invalid field must not block saving the form.
		saved := newStopInput(original)
		f.amount, f.unit = saved.amount, saved.unit
	}
	editorField(c, "停止超时", func() {
		ui.TextInput(c, &f.amount).Label("停止超时数值").Width(120).Disabled(force)
		ui.Select(c, &f.unit, []string{"毫秒", "秒", "分钟", "小时"}).Label("停止超时单位").MinWidth(88).Width(88).Disabled(force)
		if !force {
			if err != nil {
				ui.Text(c, "请输入有效的正时长").FontSize(12).TextColor(c.Theme().Danger).Grow(1)
			} else {
				ui.Text(c, "超时后直接终止进程树").FontSize(12).TextColor(c.Theme().TextMuted).Grow(1)
			}
		}
	})
}
