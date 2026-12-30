package config

import (
	"cmp"
	"errors"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/amorphobia/backrun/internal/i18n"
)

const defaultLogSize = "50MiB"

func (c Config) TimestampMode() string {
	return cmp.Or(c.LogTimestamp, "off")
}

func (c Config) RotationMode() string {
	return cmp.Or(c.LogRotate, "off")
}

// ParseLogSize accepts whole bytes or an integer with a binary unit suffix.
func ParseLogSize(s string) (int64, error) {
	i := 0
	for i < len(s) && '0' <= s[i] && s[i] <= '9' {
		i++
	}
	var unit int64
	switch strings.ToLower(s[i:]) {
	case "", "b":
		unit = 1
	case "kib":
		unit = 1 << 10
	case "mib":
		unit = 1 << 20
	case "gib":
		unit = 1 << 30
	default:
		return 0, errors.New(i18n.Text().AppLogRotateSizeInvalid)
	}
	n, err := strconv.ParseInt(s[:i], 10, 64)
	if err != nil || n > math.MaxInt64/unit {
		return 0, errors.New(i18n.Text().AppLogRotateSizeInvalid)
	}
	return n * unit, nil
}

// RotationBytes returns zero when size-based rotation is disabled.
func (c Config) RotationBytes() int64 {
	n, _ := ParseLogSize(cmp.Or(c.LogRotateSize, defaultLogSize))
	return n
}

// These aliases denote calendar periods, not elapsed durations.
func normalizeInterval(s string) string {
	switch s {
	case "1h":
		return "hourly"
	case "1d":
		return "daily"
	case "1w":
		return "weekly"
	case "1mo":
		return "monthly"
	}
	return s
}

func (c Config) RotationInterval() string {
	return cmp.Or(normalizeInterval(c.LogRotateInterval), "off")
}

// RotationKeep counts archives only. Zero retains all archives.
func (c Config) RotationKeep() uint64 {
	n, _ := strconv.ParseUint(cmp.Or(c.LogRotateKeep, "0"), 10, 64)
	return n
}

func (c Config) validateLogFields() error {
	switch c.TimestampMode() {
	case "off", "stdout", "stderr", "both":
	default:
		return errors.New(i18n.Text().AppLogTimestampInvalid)
	}
	switch c.RotationMode() {
	case "off", "startup", "online":
	default:
		return errors.New(i18n.Text().AppLogRotateInvalid)
	}
	if c.LogRotateSize != "" {
		if _, err := ParseLogSize(c.LogRotateSize); err != nil {
			return err
		}
	}
	switch c.RotationInterval() {
	case "off", "hourly", "daily", "weekly", "monthly":
	default:
		return errors.New(i18n.Text().AppLogRotateIntervalInvalid)
	}
	if c.LogRotateKeep != "" {
		if _, err := strconv.ParseUint(c.LogRotateKeep, 10, 64); err != nil {
			return errors.New(i18n.Text().AppLogRotateKeepInvalid)
		}
	}
	return nil
}

// ValidateLog checks combinations once all settings are available. Never
// probe output paths here, including potentially blocking pipes and shares.
func (c Config) ValidateLog() error {
	if err := c.validateLogFields(); err != nil {
		return err
	}
	rotate := c.RotationMode() != "off"
	if rotate && c.RotationBytes() == 0 && c.RotationInterval() == "off" {
		return errors.New(i18n.Text().AppLogRotateCondition)
	}
	stamp := c.TimestampMode()
	if !rotate && stamp == "off" {
		return nil
	}
	out, stderr := streamSetting("stdout", c.Stdout), streamSetting("stderr", c.Stderr)
	for _, stream := range []Setting{out, stderr} {
		if !stream.IsDefault && (rotate || stamp == "both" || stamp == stream.Key) && IsSpecialPath(stream.Value) {
			return errors.New(i18n.Text().AppLogFileRequired)
		}
	}
	if stamp != "off" && stamp != "both" && !out.IsDefault && !stderr.IsDefault &&
		strings.EqualFold(filepath.Clean(c.Stdout), filepath.Clean(c.Stderr)) {
		return errors.New(i18n.Text().AppLogTimestampShared)
	}
	return nil
}
