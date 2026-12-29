package config

import (
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/amorphobia/backrun/internal/i18n"
)

// EnvVar is one task-local rule. An empty Value still defines a variable
// unless Unset is true. Expand applies to the inherited environment only.
type EnvVar struct {
	Name, Value   string
	Expand, Unset bool
}

func IsEnvKey(key string) bool {
	return key == "env" || key == "env-expand" || key == "unset-env"
}

func ValidateEnvName(name string) error {
	if name == "" || strings.TrimSpace(name) != name || strings.Contains(name, "=") ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 || !validText(name) {
		return errors.New(i18n.Text().AppEnvNameInvalid)
	}
	return nil
}

func (v EnvVar) validate() error {
	if err := ValidateEnvName(v.Name); err != nil {
		return err
	}
	if v.Unset && (v.Expand || v.Value != "") {
		return errors.New(i18n.Text().AppEnvUnsetInvalid)
	}
	if !validText(v.Value) {
		return errors.New(i18n.Text().AppEnvValueInvalid)
	}
	return nil
}

// ParseEnv never includes the assignment in diagnostics.
func ParseEnv(key, arg string) (EnvVar, error) {
	var v EnvVar
	switch key {
	case "env", "env-expand":
		var ok bool
		v.Name, v.Value, ok = strings.Cut(arg, "=")
		if !ok {
			return EnvVar{}, errors.New(i18n.Text().AppEnvAssignmentInvalid)
		}
		v.Expand = key == "env-expand"
	case "unset-env":
		v.Name, v.Unset = arg, true
	default:
		return EnvVar{}, errors.New(i18n.Text().AppEnvActionInvalid)
	}
	if err := v.validate(); err != nil {
		return EnvVar{}, err
	}
	return v, nil
}

// EnvNameKey keeps lookup and duplicate detection consistent with the
// case-insensitive ordering of the Windows process environment block.
func EnvNameKey(name string) string {
	return strings.ToUpper(name)
}

func envIndex(vars []EnvVar, name string) int {
	key := EnvNameKey(name)
	return slices.IndexFunc(vars, func(v EnvVar) bool { return EnvNameKey(v.Name) == key })
}

func validateEnvironment(vars []EnvVar) error {
	seen := make(map[string]bool, len(vars))
	for _, v := range vars {
		if err := v.validate(); err != nil {
			return err
		}
		key := EnvNameKey(v.Name)
		if seen[key] {
			return errors.New(i18n.Text().AppEnvNameDuplicate)
		}
		seen[key] = true
	}
	return nil
}

func (c Config) LookupEnv(name string) (EnvVar, bool) {
	if i := envIndex(c.Environment, name); i >= 0 {
		return c.Environment[i], true
	}
	return EnvVar{}, false
}

// WithEnv replaces or appends one rule without changing the original task.
func (c Config) WithEnv(v EnvVar) Config {
	if i := envIndex(c.Environment, v.Name); i >= 0 {
		c.Environment = slices.Clone(c.Environment)
		c.Environment[i] = v
	} else {
		c.Environment = append(slices.Clip(c.Environment), v)
	}
	return c
}

// ResetEnv restores inheritance for one variable or, with an empty name, all.
func (c Config) ResetEnv(name string) Config {
	if name == "" {
		c.Environment = nil
	} else if i := envIndex(c.Environment, name); i >= 0 {
		c.Environment = slices.Delete(slices.Clone(c.Environment), i, i+1)
		if len(c.Environment) == 0 {
			c.Environment = nil
		}
	}
	return c
}
