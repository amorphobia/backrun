package desktop

import (
	"errors"
	"strconv"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/egoist/mygo/ui"
)

type logonDelayInput struct {
	amount, unit string
}

// Use the largest exact unit, so opening and saving a mixed duration such
// as 1m30s (90 seconds) never rounds it or changes the task.
func newLogonDelayInput(d time.Duration) logonDelayInput {
	unit, scale := "秒", time.Second
	switch {
	case d > 0 && d%time.Hour == 0:
		unit, scale = "小时", time.Hour
	case d > 0 && d%time.Minute == 0:
		unit, scale = "分钟", time.Minute
	}
	return logonDelayInput{strconv.FormatInt(int64(d/scale), 10), unit}
}

func (f logonDelayInput) duration() (time.Duration, error) {
	if _, err := strconv.ParseUint(f.amount, 10, 64); err != nil {
		return 0, errors.New("登录自启延迟须填写非负整数，立即启动请填 0")
	}
	suffix := map[string]string{"秒": "s", "分钟": "m", "小时": "h"}[f.unit]
	d, err := config.ParseAutostartDelay(f.amount + suffix)
	if err != nil {
		return 0, errors.New("登录自启延迟超出范围，请减小数值或选择更小的单位")
	}
	return d, nil
}

func (f *logonDelayInput) view(c *ui.Context, enabled *bool) {
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		ui.Checkbox(c, enabled, "登录时自动启动").Tooltip("关闭登录自启时保留延迟设置")
		ui.Text(c, "延迟").Margin(0, 0, 0, 16).TextColor(c.Theme().TextMuted)
		ui.TextInput(c, &f.amount).Label("登录自启延迟").Width(104).Disabled(!*enabled).Tooltip("填 0 表示登录时立即启动")
		ui.Select(c, &f.unit, []string{"秒", "分钟", "小时"}).Label("登录自启延迟单位").Width(88).Disabled(!*enabled)
	})
}
