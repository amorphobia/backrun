package core

import (
	"slices"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
)

func TestTaskLanguage(t *testing.T) {
	defer i18n.Set("zh-CN")
	original := config.Config{Executable: `C:\工具\worker.exe`}
	edited := original
	edited.Arguments = []string{"--lang", "zh", "中文"}
	edited.StopMethod = "ctrl-c"
	check := CheckResult{Key: "stdout", Level: "warning"}
	details := instance.Details{ConfigState: instance.ConfigPending, ChangedKeys: instance.ChangedKeys(original, edited)}
	details.Phase = instance.Stopping
	for _, tc := range []struct{ locale, label, phase, pending, validation string }{
		{"en-US", "Standard output", "Stopping", "Restart required (Arguments, Stop method)", "positive duration"},
		{"zh-CN", "标准输出", "正在停止", "待重启（启动参数、停止方式）", "正时长"},
	} {
		i18n.Set(tc.locale)
		if check.Label() != tc.label || details.PhaseText() != tc.phase || details.ConfigText() != tc.pending {
			t.Errorf("%s: got %q, %q, %q", tc.locale, check.Label(), details.PhaseText(), details.ConfigText())
		}
		bad := "0s"
		if _, err := original.With("stop-timeout", &bad); err == nil || !strings.Contains(err.Error(), tc.validation) {
			t.Errorf("%s: %v", tc.locale, err)
		}
		if !slices.Equal(instance.ChangedKeys(original, edited), []string{"arguments", "stop-method"}) {
			t.Fatal("language altered machine-readable keys")
		}
	}
}
