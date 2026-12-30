package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestValidateName(t *testing.T) {
	// Supplementary characters need two UTF-16 units in a scheduler path.
	limit := strings.Repeat("𠮷", 125)
	for _, name := range []string{"mihomo", "服务 A", "a..b", "A & B", limit} {
		if err := ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q): %v", name, err)
		}
	}
	for _, name := range []string{
		"", " ", " x", "x\u3000", ".", "..", "x.", "x\ty", "x\x00", "x\xff", "x\uffff",
		"NUL", "con", "COM1", "LPT9", `a\b`, "a/b", "a:b", "a*", "a?", `a"`, "a<", "a>", "a|", limit + "x",
	} {
		if err := ValidateName(name); err == nil {
			t.Errorf("invalid name accepted %q", name)
		}
	}
}

func TestValidateNewName(t *testing.T) {
	for _, pair := range [][2]string{{"", "new"}, {"old", "NUL"}, {"demo", "demo"}, {"任务 A", "任务 a"}} {
		if err := ValidateNewName(pair[0], pair[1]); err == nil {
			t.Errorf("accepted invalid names %q", pair)
		}
	}
	if err := ValidateNewName("旧名称", "-新名称 1"); err != nil {
		t.Fatal(err)
	}
}

func TestNewResolvesOnlyFilePaths(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {}, {""}, {"-d", `..\相对 目录`, "", "  "}} {
		c, err := New(`.\工具 A\app.exe`, args)
		if err != nil || c.Executable != filepath.Join(cwd, "工具 A", "app.exe") || !slices.Equal(c.Arguments, args) {
			t.Fatalf("New with args %q = %#v, %v", args, c, err)
		}
		for _, key := range []string{"working-directory", "stdin", "stdout", "stderr"} {
			value := filepath.Join("相对路径", key)
			c, err = c.With(key, &value)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := c.Get(key); err != nil || got != filepath.Join(cwd, value) {
				t.Errorf("Get(%q) = %q, %v", key, got, err)
			}
		}
		if !slices.Equal(c.Arguments, args) {
			t.Errorf("path updates changed target arguments to %q", c.Arguments)
		}
	}
}

func TestChangeExecutable(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	path := `.\工具 A\worker.exe`
	want := filepath.Join(cwd, "工具 A", "worker.exe")
	for _, dir := range []string{"", `C:\old`} {
		c := Config{Executable: `C:\old\app.exe`, WorkingDirectory: dir, Arguments: []string{"", "-t"},
			Environment: []EnvVar{{Name: "MODE", Value: "test"}}, Autostart: true, Restart: "always"}
		next, err := c.With("executable", &path)
		if err != nil {
			t.Fatal(err)
		}
		c.Executable = want
		if !reflect.DeepEqual(c, next) {
			t.Fatalf("unexpected configuration: %+v", next)
		}
		if dir == "" {
			dir = filepath.Dir(want)
		}
		if next.Directory() != dir {
			t.Errorf("working directory = %q, want %q", next.Directory(), dir)
		}
		if _, err := next.With("executable", nil); err == nil {
			t.Fatal("reset mandatory executable")
		}
	}
}

func TestSetAndReset(t *testing.T) {
	base := Config{Executable: `C:\bin\工具.exe`, Arguments: []string{"", "x y"}}
	settings := []struct{ key, fallback, override string }{
		{"description", "", "示例 & <说明>"},
		{"autostart", "false", "true"},
		{"working-directory", `C:\bin`, `D:\work`},
		{"stdin", "NUL", `D:\in`},
		{"stdout", "NUL", `D:\out`},
		{"stderr", "NUL", `D:\err`},
		{"log-timestamp", "off", "both"},
		{"log-rotate", "off", "online"},
		{"log-rotate-size", "50MiB", "20MiB"},
		{"log-rotate-interval", "off", "monthly"},
		{"log-rotate-keep", "0", "5"},
		{"restart", "never", "on-failure"},
		{"restart-delay", "5s", "350ms"},
		{"restart-max-delay", "", "1m"},
		{"restart-limit", "0", "3"},
		{"restart-reset-after", "1m", "45s"},
		{"stop-method", "auto", "ctrl-c"},
		{"stop-timeout", "10s", "1500ms"},
	}
	check := func(c Config, key, want string) {
		t.Helper()
		if got, err := c.Get(key); err != nil || got != want {
			t.Fatalf("Get(%q) = %q, %v, want %q", key, got, err, want)
		}
	}
	c := base
	for _, s := range settings {
		check(c, s.key, s.fallback)
		next, err := c.With(s.key, &s.override)
		if err != nil {
			t.Fatalf("set %q: %v", s.key, err)
		}
		c = next
	}
	if c.Delay() != 350*time.Millisecond || base.Delay() != 5*time.Second {
		t.Fatalf("delay = %v, original = %v", c.Delay(), base.Delay())
	}
	for _, s := range settings {
		check(c, s.key, s.override)
		next, err := c.With(s.key, nil)
		if err != nil {
			t.Fatalf("reset %q: %v", s.key, err)
		}
		check(next, s.key, s.fallback)
		c = next
	}
	if !reflect.DeepEqual(c, base) {
		t.Errorf("reset left overrides or changed other fields: %#v", c)
	}
}

func TestSettingsExplicitDefaults(t *testing.T) {
	c := Config{Executable: "C:\\bin\\app.exe", Arguments: []string{"--verbose"}}
	for key, value := range map[string]string{
		"autostart": "false", "description": "", "working-directory": "c:\\BIN\\.",
		"stdin": "NUL", "stdout": "nul", "stderr": "\\\\.\\NUL",
		"log-timestamp": "off", "log-rotate": "off", "log-rotate-size": "51200KiB",
		"log-rotate-interval": "off", "log-rotate-keep": "00",
		"restart": "never", "restart-delay": "5000ms",
		"restart-limit": "0", "restart-reset-after": "60s",
		"stop-method": "auto", "stop-timeout": "10000ms",
	} {
		var err error
		c, err = c.With(key, &value)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range c.Settings() {
		if !s.IsDefault {
			t.Errorf("%s = %q should match its default", s.Key, s.Value)
		}
	}
	if got, err := c.Get("restart-delay"); err != nil || got != "5000ms" {
		t.Fatalf("saved delay = %q, %v", got, err)
	}
	if got, err := c.Get("stop-timeout"); err != nil || got != "10000ms" {
		t.Fatalf("saved stop timeout = %q, %v", got, err)
	}
}

func TestInvalidValues(t *testing.T) {
	c := Config{Executable: `C:\bin\app.exe`}
	for key, values := range map[string][]string{
		"unknown": {"value"}, "autostart": {"", "1", "False", "yes"},
		"log-timestamp":       {"", "out", "on", "true"},
		"log-rotate":          {"", "always", "true"},
		"log-rotate-size":     {"", "B", "-1", "+1", "0.5GiB", "1 KB", "2MB", "1h", "9223372036854775808", "8589934592GiB"},
		"log-rotate-interval": {"", "day", "2h", "1m", "60m", "never"},
		"log-rotate-keep":     {"", "+1", "-1", "1.5", " 1", "18446744073709551616"},
		"restart":             {"", "sometimes"}, "restart-delay": {"", "0s", "-1ms", "5", "NaN", "99999999999999h"},
		"restart-max-delay":   {"", "0", "-1s", "5", "99999999999999h"},
		"restart-limit":       {"", "-1", "+1", "1.5", "1s", " 2", "1_000", "0x10", "18446744073709551616"},
		"restart-reset-after": {"", "0s", "-1s", "10", "99999999999999h"},
		"stop-method":         {"", "Ctrl+C", "wm-quit", " force", "ctrl-break"},
		"stop-timeout":        {"", "0", "-1ms", "20", "99999999999999h"},
		"working-directory":   {" ", "a?"}, "stdin": {""}, "stdout": {"x|y"}, "stderr": {"*.err"},
		"description": {"a\x00b", "\xff"},
	} {
		for _, value := range values {
			if _, err := c.With(key, &value); err == nil {
				t.Errorf("accepted %q = %q", key, value)
			}
		}
	}
	if _, err := c.Get("unknown"); err == nil {
		t.Error("read unknown key")
	}
	if _, err := c.With("unknown", nil); err == nil {
		t.Error("reset unknown key")
	}
	for _, path := range []string{"", " ", "a\x00b", "x*y", `"app.exe"`} {
		if _, err := New(path, nil); err == nil {
			t.Errorf("accepted executable path %q", path)
		}
	}
	for _, bad := range []Config{
		{}, {Executable: "app.exe"}, {Executable: c.Executable, WorkingDirectory: "."},
		{Executable: c.Executable, Stdout: "out.txt"}, {Executable: c.Executable, Arguments: []string{"ok", "x\x01"}},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("accepted invalid saved config %#v", bad)
		}
	}
}

func TestStopSettings(t *testing.T) {
	var c Config
	if c.StopMode() != "auto" || c.StopDelay() != 10*time.Second {
		t.Fatalf("unexpected defaults: %s, %v", c.StopMode(), c.StopDelay())
	}
	c.StopTimeout = "25h30s"
	for _, method := range []string{"force", "ctrl-c", "wm-close", "auto"} {
		next, err := c.With("stop-method", &method)
		if err != nil || next.StopMode() != method || next.StopDelay() != 25*time.Hour+30*time.Second {
			t.Fatalf("setting %q lost the saved timeout: %+v, %v", method, next, err)
		}
		c = next
	}
	c.StopMethod, c.StopTimeout = "force", "0s"
	if err := c.ValidateStop(); err == nil {
		t.Fatal("force accepted an invalid saved timeout")
	}
}

func TestRestartSettings(t *testing.T) {
	c := Config{Executable: `C:\test.exe`}
	if c.MaxDelay() != 0 || c.Limit() != 0 || c.ResetAfter() != time.Minute {
		t.Fatalf("unexpected defaults: %v, %d, %v", c.MaxDelay(), c.Limit(), c.ResetAfter())
	}
	// A cap below the default delay can precede the initial delay in add.
	value := "2s"
	c, err := c.With("restart-max-delay", &value)
	if err != nil || c.Validate() == nil || c.ValidateRestart() == nil {
		t.Fatalf("cross-field validation at wrong stage: %v", err)
	}
	c.RestartDelay = "2000ms"
	c.RestartLimit = "18446744073709551615"
	c.RestartResetAfter = "1250ms"
	if err := c.Validate(); err != nil || c.MaxDelay() != 2*time.Second || c.Limit() != ^uint64(0) || c.ResetAfter() != 1250*time.Millisecond {
		t.Fatalf("valid settings rejected or changed: %v", err)
	}
	c.Executable = ""
	if err := c.ValidateRestart(); err != nil {
		t.Fatalf("valid restart settings require no executable: %v", err)
	}
}

func TestRetryDelay(t *testing.T) {
	for _, tc := range []struct {
		initial, ceiling string
		count            uint64
		want             time.Duration
	}{
		{"", "", ^uint64(0), 5 * time.Second},
		{"", "1m", 0, 5 * time.Second},
		{"", "1m", 1, 10 * time.Second},
		{"", "1m", 3, 40 * time.Second},
		{"", "1m", 4, time.Minute},
		{"", "1m", ^uint64(0), time.Minute},
		{"1ns", "3ns", 1, 2 * time.Nanosecond},
		{"1ns", "3ns", 2, 3 * time.Nanosecond},
		{"1ns", "9223372036854775807ns", 62, 1 << 62},
		{"1ns", "9223372036854775807ns", 63, 1<<63 - 1},
		{"9223372036854775806ns", "9223372036854775807ns", 1, 1<<63 - 1},
	} {
		c := Config{RestartDelay: tc.initial, RestartMaxDelay: tc.ceiling}
		if err := c.ValidateRestart(); err != nil {
			t.Fatal(err)
		}
		if got := c.RetryDelay(tc.count); got != tc.want {
			t.Errorf("initial %q, ceiling %q, consecutive %d: got %s, want %s", tc.initial, tc.ceiling, tc.count, got, tc.want)
		}
	}
}
