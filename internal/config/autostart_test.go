package config

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestAutostartDelay(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		seconds  int
	}{
		{"0", "0s", 0},
		{"0s", "0s", 0},
		{"5s", "5s", 5},
		{"60s", "1m", 60},
		{"1m30s", "1m30s", 90},
		{"3600s", "1h", 3600},
		{"1h5s", "1h5s", 3605},
		{"25h10m30s", "25h10m30s", 90630},
	} {
		d, err := ParseAutostartDelay(tc.in)
		if err != nil || d != time.Duration(tc.seconds)*time.Second || FormatAutostartDelay(d) != tc.want {
			t.Errorf("%s: %s, %v", tc.in, d, err)
		}
	}
	for _, bad := range []string{"", "5", "1.5s", "999ms", "-5s", "PT30S", " 5s", "999999999999h"} {
		if _, err := (Config{}).With("autostart-delay", &bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, bad := range []time.Duration{-time.Second, time.Second + time.Nanosecond} {
		if err := (Config{Executable: `C:\test.exe`, AutostartDelay: bad}).Validate(); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestAutostartTransitions(t *testing.T) {
	c := Config{}
	for _, tc := range []struct {
		key, value, delay, text string
		enabled, trigger        bool
	}{
		{"autostart-delay", "90s", "1m30s", "关闭，保留延迟 1 分钟 30 秒", false, true},
		{"autostart", "true", "1m30s", "开启，延迟 1 分钟 30 秒", true, true},
		{"autostart", "false", "1m30s", "关闭，保留延迟 1 分钟 30 秒", false, true},
		{"autostart-delay", "", "0s", "关闭", false, false},
		{"autostart", "true", "0s", "开启", true, true},
		{"autostart-delay", "1h", "1h", "开启，延迟 1 小时", true, true},
		{"autostart", "", "1h", "关闭，保留延迟 1 小时", false, true},
		{"autostart-delay", "0s", "0s", "关闭", false, false},
	} {
		var val *string
		if tc.value != "" {
			val = &tc.value
		}
		next, err := c.With(tc.key, val)
		if err != nil {
			t.Fatal(err)
		}
		c = next
		delay, err := c.Get("autostart-delay")
		if err != nil || delay != tc.delay || c.AutostartText() != tc.text || c.Autostart != tc.enabled || c.NeedsLogonTrigger() != tc.trigger {
			t.Fatalf("%s %s: %q, %q, trigger %v, err %v", tc.key, tc.value, delay, c.AutostartText(), c.NeedsLogonTrigger(), err)
		}
	}
}

func TestAutostartDelayXML(t *testing.T) {
	c := Config{Executable: `C:\test.exe`}
	plain, _ := Encode(c)
	for _, enabled := range []bool{false, true} {
		for _, d := range []time.Duration{0, 90 * time.Second} {
			c.Autostart, c.AutostartDelay = enabled, d
			internal, err := Encode(c)
			if err != nil || internal != plain {
				t.Fatalf("logon settings changed Data: %q, %v", internal, err)
			}
			data, err := EncodeExport("demo", c)
			if err != nil || bytes.Contains(data, []byte("<AutostartDelay>")) != (d != 0) {
				t.Fatalf("unexpected XML: %s, %v", data, err)
			}
			_, saved, err := DecodeExport(data, `D:\`)
			if err != nil || saved.AutostartDelay != d || saved.Autostart != enabled {
				t.Fatalf("logon settings lost: %+v, %v", saved, err)
			}
		}
	}
	element := "<AutostartDelay>30s</AutostartDelay>"
	if _, err := Decode(strings.Replace(plain, "</Backrun>", element+"</Backrun>", 1)); err == nil {
		t.Fatal("accepted login delay inside Data")
	}
	for _, field := range []string{element + element, "<AutostartDelay/>", "<AutostartDelay>250ms</AutostartDelay>"} {
		doc := exportStart + "<Name>demo</Name><Process><Executable>app.exe</Executable></Process>" + field + exportEnd
		if _, _, err := DecodeExport([]byte(doc), `C:\`); err == nil {
			t.Errorf("accepted %s", field)
		}
	}
}
