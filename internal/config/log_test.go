package config

import (
	"math"
	"testing"
)

func TestLogSize(t *testing.T) {
	for text, want := range map[string]int64{
		"0": 0, "001": 1, "9B": 9, "12KiB": 12 << 10, "50mib": 50 << 20, "8GiB": 8 << 30,
		"8589934591GiB": 8589934591 << 30, "9223372036854775807": math.MaxInt64,
	} {
		if got, err := ParseLogSize(text); err != nil || got != want {
			t.Errorf("ParseLogSize(%q) = %d, %v, want %d", text, got, err, want)
		}
	}
}

func TestLogRotationSettings(t *testing.T) {
	c := Config{Executable: `C:\app.exe`}
	if c.RotationMode() != "off" || c.RotationBytes() != 50<<20 || c.RotationInterval() != "off" ||
		c.TimestampMode() != "off" || c.RotationKeep() != 0 {
		t.Fatal("unexpected log defaults")
	}
	// The size can be disabled before the time condition is supplied in add.
	c, err := c.With("log-rotate", new("online"))
	if err != nil || c.Validate() != nil {
		t.Fatalf("using default size without output paths: %v", err)
	}
	c, err = c.With("log-rotate-size", new("0"))
	if err != nil || c.Validate() == nil || c.ValidateLog() == nil {
		t.Fatalf("cross-field validation at wrong stage: %v", err)
	}
	for short, want := range map[string]string{"1h": "hourly", "1d": "daily", "1w": "weekly", "1mo": "monthly"} {
		next, err := c.With("log-rotate-interval", &short)
		if err != nil || next.Validate() != nil || next.LogRotateInterval != want || next.RotationInterval() != want {
			t.Errorf("interval %q: %+v, %v", short, next, err)
		}
	}
	c.LogRotate, c.LogRotateKeep = "off", "18446744073709551615"
	if err := c.ValidateLog(); err != nil || c.RotationKeep() != math.MaxUint64 {
		t.Fatalf("inactive settings: %+v, %v", c, err)
	}
}

func TestLogPaths(t *testing.T) {
	c := Config{Executable: `C:\app.exe`, Stdout: `C:\tmp\log.txt`, Stderr: `c:/TMP/./LOG.txt`}
	for _, mode := range []string{"off", "stdout", "stderr", "both"} {
		c.LogTimestamp = mode
		if err := c.Validate(); (err == nil) != (mode == "off" || mode == "both") {
			t.Errorf("same output, timestamp %q: %v", mode, err)
		}
	}
	c.LogTimestamp, c.LogRotate = "stdout", "startup"
	for _, path := range []string{"", "NUL", `\\.\nul`, "//./NUL"} {
		c.Stdout, c.Stderr = path, path
		if err := c.ValidateLog(); err != nil {
			t.Errorf("unused stream %q: %v", path, err)
		}
	}
	for _, path := range []string{`\\.\pipe\test`, `\\server\pipe\test`, `\\.\PhysicalDrive0`, `C:\CON`, `C:\out.log:stream`} {
		c.Stdout, c.Stderr = `C:\out.log`, path
		c.LogTimestamp, c.LogRotate = "stdout", "off"
		if err := c.Validate(); err != nil {
			t.Errorf("unprocessed stream %q: %v", path, err)
		}
		c.LogTimestamp = "stderr"
		if c.ValidateLog() == nil {
			t.Errorf("accepted timestamps for %q", path)
		}
		c.LogTimestamp, c.LogRotate = "off", "online"
		if c.ValidateLog() == nil {
			t.Errorf("accepted rotation for %q", path)
		}
	}
}
