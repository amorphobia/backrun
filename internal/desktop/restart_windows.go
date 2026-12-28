package desktop

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/config"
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
		ui.TextInput(c, value).Label(label + "输入框").Placeholder(off).Width(120).Disabled(!t.enabled)
		if ui.Checkbox(c, &t.enabled, caption).Changed() {
			*value, t.other = t.other, *value
		}
	})
}

func (e *taskEditor) validateRestart() error {
	if e.backoff.enabled && e.draft.RestartMaxDelay == "" {
		return errors.New("启用指数退避时，请填写最大延迟")
	}
	if e.limited.enabled && e.draft.Limit() == 0 {
		return errors.New("连续重启次数上限必须为正整数")
	}
	return e.draft.ValidateRestart()
}

func (e *taskEditor) restart(c *ui.Context) {
	never := "never"
	if e.original.Restart == "" {
		never = "" // Preserve an omitted default after switching back.
	}
	editorField(c, "自动重启", func() {
		ui.RadioGroup(c, func() {
			ui.Radio(c, &e.draft.Restart, never, "从不")
			ui.Radio(c, &e.draft.Restart, "on-failure", "失败时")
			ui.Radio(c, &e.draft.Restart, "always", "始终")
		}).Row().Gap(18).Label("自动重启")
	})
	editorField(c, "初始延迟", func() {
		ui.TextInput(c, &e.draft.RestartDelay).Label("初始延迟输入框").Placeholder("5s").Width(120)
		ui.Text(c, "例如 500ms、10s 或 1m").Grow(1).TextColor(c.Theme().TextMuted)
	})
	e.backoff.field(c, "最大延迟", "指数退避", "固定延迟", &e.draft.RestartMaxDelay)
	e.limited.field(c, "重启上限", "限制连续重启次数", "不限", &e.draft.RestartLimit)
	editorField(c, "稳定运行", func() {
		ui.TextInput(c, &e.draft.RestartResetAfter).Label("稳定运行时间").Placeholder("1m").Width(120)
		ui.Text(c, "进程树运行满此时长后重置次数和延迟").Grow(1).TextColor(c.Theme().TextMuted)
	})
	ui.Divider(c)
	editorField(c, "预计间隔", func() {
		if err := e.validateRestart(); err != nil {
			ui.Text(c, err.Error()).Grow(1).MinWidth(0).TextColor(c.Theme().Danger)
			return
		}
		ui.Text(c, retryPreview(e.draft)).Grow(1).MinWidth(0)
	})
	if e.limited.enabled {
		editorHint(c, "首次启动不计入上限。用尽次数后，若本轮运行未满稳定时长就退出，将停止重试。")
	}
	editorHint(c, "自动重启沿用监管器启动时的配置。")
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
	if cfg.Policy() == "never" {
		return "不自动重启"
	}
	limit := cfg.Limit()
	if cfg.RetryDelay(0) == cfg.RetryDelay(1) {
		text := "固定 " + retryDuration(cfg.Delay())
		if limit > 0 {
			text += fmt.Sprintf("，最多连续重启 %d 次", limit)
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
	if cfg.Policy() == "never" {
		return "从不"
	}
	text := "失败时"
	if cfg.Policy() == "always" {
		text = "始终"
	}
	if cfg.MaxDelay() == 0 {
		text += "，延迟 " + retryDuration(cfg.Delay())
	} else {
		text += "，指数退避 " + retryDuration(cfg.Delay()) + " 至 " + retryDuration(cfg.MaxDelay())
	}
	if n := cfg.Limit(); n > 0 {
		text += fmt.Sprintf("，连续上限 %d 次", n)
	}
	if cfg.MaxDelay() > 0 || cfg.Limit() > 0 || cfg.RestartResetAfter != "" {
		text += "，稳定运行 " + retryDuration(cfg.ResetAfter()) + " 后重置"
	}
	return text
}
