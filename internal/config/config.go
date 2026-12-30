// Package config describes a task independently of COM and the command line.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/amorphobia/backrun/internal/i18n"
)

type Config struct {
	Description           string
	Autostart             bool
	AutostartDelay        time.Duration
	Executable            string
	Arguments             []string
	WorkingDirectory      string
	Environment           []EnvVar
	Stdin, Stdout, Stderr string
	LogTimestamp          string
	LogRotate             string
	LogRotateSize         string
	LogRotateInterval     string
	LogRotateKeep         string
	Restart, RestartDelay string
	RestartMaxDelay       string
	RestartLimit          string
	RestartResetAfter     string
	StopMethod            string
	StopTimeout           string
}

func ValidateName(name string) error {
	// Leave room for the folder and terminator in a MAX_PATH task path.
	// Windows can impose a shorter limit on the underlying task file.
	if name == "" || strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") ||
		strings.ContainsAny(name, "\\/:*?\"<>|") || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		!filepath.IsLocal(name) || !validText(name) || len(utf16.Encode([]rune(name))) > 250 {
		return errors.New(i18n.Text().AppTaskNameInvalid)
	}
	return nil
}

// ValidateNewName checks the source and destination of a copy or rename.
// Task Scheduler does not distinguish names by case.
func ValidateNewName(name, newName string) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	if err := ValidateName(newName); err != nil {
		return fmt.Errorf(i18n.Text().AppNewNameInvalid, err)
	}
	if strings.EqualFold(name, newName) {
		return errors.New(i18n.Text().AppNewNameMatches)
	}
	return nil
}

func validText(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool {
		return (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0xfffe || r == 0xffff
	}) < 0
}

// IsSpecialPath identifies paths that should not be probed as ordinary files.
// Even Stat can open a handle to a named pipe or a device on Windows.
func IsSpecialPath(path string) bool {
	path = filepath.FromSlash(path)
	volume := filepath.VolumeName(path)
	rest := strings.TrimLeft(path[len(volume):], `\`)
	volume = strings.ToUpper(volume)
	if strings.HasPrefix(volume, `\\.\`) || strings.HasPrefix(volume, `\\?\`) ||
		strings.HasSuffix(volume, `\PIPE`) || strings.HasSuffix(volume, `\MAILSLOT`) {
		return true
	}
	// IsLocal rejects NTFS alternate stream names (colons after the volume)
	// and reserved DOS device names such as CON and COM1.
	return rest != "" && !filepath.IsLocal(rest)
}

func validatePath(path string) error {
	if strings.TrimSpace(path) == "" || !validText(path) || strings.ContainsAny(path, "\"<>|*?") {
		return errors.New(i18n.Text().AppPathInvalid)
	}
	return nil
}

func absolute(path string) (string, error) {
	if err := validatePath(path); err != nil {
		return "", err
	}
	return filepath.Abs(path)
}

func New(exe string, args []string) (Config, error) {
	path, err := absolute(exe)
	if err != nil {
		return Config{}, err
	}
	c := Config{Executable: path, Arguments: args}
	return c, c.Validate()
}

func (c Config) Directory() string {
	if c.WorkingDirectory != "" {
		return c.WorkingDirectory
	}
	return filepath.Dir(c.Executable)
}

func (c Config) Policy() string {
	if c.Restart == "" {
		return "never"
	}
	return c.Restart
}

func (c Config) Delay() time.Duration {
	if c.RestartDelay == "" {
		return 5 * time.Second
	}
	d, _ := time.ParseDuration(c.RestartDelay)
	return d
}

// MaxDelay returns zero when automatic restarts use a fixed delay.
func (c Config) MaxDelay() time.Duration {
	if c.RestartMaxDelay == "" {
		return 0
	}
	d, _ := time.ParseDuration(c.RestartMaxDelay)
	return d
}

// Limit counts consecutive automatic restarts, excluding the initial launch.
// Zero allows unlimited retries.
func (c Config) Limit() uint64 {
	if c.RestartLimit == "" {
		return 0
	}
	n, _ := strconv.ParseUint(c.RestartLimit, 10, 64)
	return n
}

func (c Config) ResetAfter() time.Duration {
	if c.RestartResetAfter == "" {
		return time.Minute
	}
	d, _ := time.ParseDuration(c.RestartResetAfter)
	return d
}

func (c Config) StopMode() string {
	return cmp.Or(c.StopMethod, "auto")
}

// StopDelay is the total grace period across all stop methods.
func (c Config) StopDelay() time.Duration {
	if c.StopTimeout == "" {
		return 10 * time.Second
	}
	d, _ := time.ParseDuration(c.StopTimeout)
	return d
}

// ValidateStop checks the timeout even when force temporarily disables it.
func (c Config) ValidateStop() error {
	switch c.StopMode() {
	case "auto", "ctrl-c", "wm-close", "force":
	default:
		return errors.New(i18n.Text().AppStopMethodInvalid)
	}
	if c.StopDelay() <= 0 {
		return errors.New(i18n.Text().AppStopTimeoutInvalid)
	}
	return nil
}

// RetryDelay takes the number of consecutive retries already started.
// Compare before multiplying so even a very long sequence cannot overflow.
func (c Config) RetryDelay(consecutive uint64) time.Duration {
	delay, ceiling := c.Delay(), c.MaxDelay()
	if ceiling <= 0 || delay <= 0 {
		return delay
	}
	if delay > ceiling>>consecutive {
		return ceiling
	}
	return delay << consecutive
}

// ValidateArguments checks the target's argument list without requiring an executable.
func ValidateArguments(args []string) error {
	for _, arg := range args {
		if !validText(arg) {
			return errors.New(i18n.Text().AppArgumentsInvalid)
		}
	}
	return nil
}

func (c Config) Validate() error {
	if c.Executable == "" {
		return errors.New(i18n.Text().AppExecutableMissing)
	}
	for _, p := range []string{c.Executable, c.WorkingDirectory, c.Stdin, c.Stdout, c.Stderr} {
		if p == "" {
			continue
		}
		if _, err := absolute(p); err != nil || !filepath.IsAbs(p) {
			return errors.New(i18n.Text().AppAbsolutePathRequired)
		}
	}
	if err := ValidateArguments(c.Arguments); err != nil {
		return err
	}
	if err := validateEnvironment(c.Environment); err != nil {
		return err
	}
	if !validText(c.Description) {
		return errors.New(i18n.Text().AppDescriptionInvalid)
	}
	if c.AutostartDelay < 0 || c.AutostartDelay%time.Second != 0 {
		return invalidAutostartDelay()
	}
	if err := c.ValidateLog(); err != nil {
		return err
	}
	if err := c.ValidateRestart(); err != nil {
		return err
	}
	return c.ValidateStop()
}

// ValidateRestart checks a complete restart policy independently of the target.
func (c Config) ValidateRestart() error {
	if err := c.validateRestartFields(); err != nil {
		return err
	}
	// Check the pair only after all options have been applied, in any order.
	if c.RestartMaxDelay != "" && c.MaxDelay() < c.Delay() {
		return errors.New(i18n.Text().AppRestartCapTooSmall)
	}
	return nil
}

func (c Config) validateRestartFields() error {
	switch c.Policy() {
	case "never", "on-failure", "always":
	default:
		return errors.New(i18n.Text().AppRestartPolicyInvalid)
	}
	if c.Delay() <= 0 {
		return errors.New(i18n.Text().AppRestartDelayInvalid)
	}
	if c.RestartMaxDelay != "" && c.MaxDelay() <= 0 {
		return errors.New(i18n.Text().AppRestartCapInvalid)
	}
	if c.RestartLimit != "" {
		if _, err := strconv.ParseUint(c.RestartLimit, 10, 64); err != nil {
			return errors.New(i18n.Text().AppRestartLimitInvalid)
		}
	}
	if c.ResetAfter() <= 0 {
		return errors.New(i18n.Text().AppRestartResetInvalid)
	}
	return nil
}

type Setting struct {
	Key, Value string
	IsDefault  bool
}

func IsNullStream(path string) bool {
	return path == "" || strings.EqualFold(path, "NUL") || strings.EqualFold(filepath.FromSlash(path), `\\.\NUL`)
}

func streamSetting(key, path string) Setting {
	value := cmp.Or(path, "NUL")
	return Setting{key, value, IsNullStream(value)}
}

// Settings lists optional scalar keys only, in help order. Compare effective
// values while preserving the saved spelling for single-key queries.
func (c Config) Settings() []Setting {
	defaults := Config{Executable: c.Executable}
	dir := c.Directory()
	return []Setting{
		{"description", c.Description, c.Description == ""},
		{"autostart", strconv.FormatBool(c.Autostart), !c.Autostart},
		{"autostart-delay", FormatAutostartDelay(c.AutostartDelay), c.AutostartDelay == 0},
		{"working-directory", dir, strings.EqualFold(filepath.Clean(dir), defaults.Directory())},
		streamSetting("stdin", c.Stdin),
		streamSetting("stdout", c.Stdout),
		streamSetting("stderr", c.Stderr),
		{"log-timestamp", c.TimestampMode(), c.TimestampMode() == defaults.TimestampMode()},
		{"log-rotate", c.RotationMode(), c.RotationMode() == defaults.RotationMode()},
		{"log-rotate-size", cmp.Or(c.LogRotateSize, defaultLogSize), c.RotationBytes() == defaults.RotationBytes()},
		{"log-rotate-interval", c.RotationInterval(), c.RotationInterval() == defaults.RotationInterval()},
		{"log-rotate-keep", cmp.Or(c.LogRotateKeep, "0"), c.RotationKeep() == 0},
		{"restart", c.Policy(), c.Policy() == defaults.Policy()},
		{"restart-delay", cmp.Or(c.RestartDelay, defaults.Delay().String()), c.Delay() == defaults.Delay()},
		{"restart-max-delay", c.RestartMaxDelay, c.RestartMaxDelay == ""},
		{"restart-limit", cmp.Or(c.RestartLimit, "0"), c.Limit() == 0},
		{"restart-reset-after", cmp.Or(c.RestartResetAfter, "1m"), c.ResetAfter() == defaults.ResetAfter()},
		{"stop-method", c.StopMode(), c.StopMode() == defaults.StopMode()},
		{"stop-timeout", cmp.Or(c.StopTimeout, defaults.StopDelay().String()), c.StopDelay() == defaults.StopDelay()},
	}
}

func (c Config) Get(key string) (string, error) {
	if key == "executable" {
		return c.Executable, nil
	}
	for _, s := range c.Settings() {
		if s.Key == key {
			return s.Value, nil
		}
	}
	return "", fmt.Errorf(i18n.Text().AppGetUnknown, key)
}

// With checks a setting independently of the target. Call Validate before
// registering a complete definition. A nil value removes an override.
func (c Config) With(key string, value *string) (Config, error) {
	var s string
	if value != nil {
		s = *value
	}
	switch key {
	case "description":
		if !validText(s) {
			return c, errors.New(i18n.Text().AppDescriptionInvalid)
		}
		c.Description = s
	case "autostart":
		if value != nil && s != "true" && s != "false" {
			return c, errors.New(i18n.Text().AppAutoInvalid)
		}
		c.Autostart = s == "true"
	case "autostart-delay":
		if value == nil {
			c.AutostartDelay = 0
		} else {
			delay, err := ParseAutostartDelay(s)
			if err != nil {
				return c, err
			}
			c.AutostartDelay = delay
		}
	case "executable", "working-directory", "stdin", "stdout", "stderr":
		if key == "executable" && value == nil {
			return c, errors.New(i18n.Text().AppExecutableRequired)
		}
		if value != nil {
			path, err := absolute(s)
			if err != nil {
				return c, fmt.Errorf("%s: %w", key, err)
			}
			s = path
		}
		target := map[string]*string{
			"executable": &c.Executable, "working-directory": &c.WorkingDirectory,
			"stdin": &c.Stdin, "stdout": &c.Stdout, "stderr": &c.Stderr,
		}
		*target[key] = s
	case "log-timestamp", "log-rotate", "log-rotate-size", "log-rotate-interval", "log-rotate-keep":
		if value != nil && s == "" {
			return c, fmt.Errorf(i18n.Text().AppSettingEmpty, key)
		}
		target := map[string]*string{
			"log-timestamp": &c.LogTimestamp, "log-rotate": &c.LogRotate, "log-rotate-size": &c.LogRotateSize,
			"log-rotate-interval": &c.LogRotateInterval, "log-rotate-keep": &c.LogRotateKeep,
		}
		if key == "log-rotate-interval" {
			s = normalizeInterval(s)
		}
		*target[key] = s
		return c, c.validateLogFields()
	case "restart", "restart-delay", "restart-max-delay", "restart-limit", "restart-reset-after", "stop-method", "stop-timeout":
		if value != nil && s == "" {
			return c, fmt.Errorf(i18n.Text().AppSettingEmpty, key)
		}
		target := map[string]*string{
			"restart": &c.Restart, "restart-delay": &c.RestartDelay, "restart-max-delay": &c.RestartMaxDelay,
			"restart-limit": &c.RestartLimit, "restart-reset-after": &c.RestartResetAfter,
			"stop-method": &c.StopMethod, "stop-timeout": &c.StopTimeout,
		}
		*target[key] = s
		if key == "stop-method" || key == "stop-timeout" {
			return c, c.ValidateStop()
		}
		return c, c.validateRestartFields()
	default:
		return c, fmt.Errorf(i18n.Text().AppSetUnknown, key)
	}
	return c, nil
}
