package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
)

type envDetails struct {
	Name   string  `json:"name"`
	Action string  `json:"action"`
	Value  *string `json:"value"` // nil for unset, distinct from an empty value.
}

func envAction(v config.EnvVar) string {
	switch {
	case v.Unset:
		return "unset"
	case v.Expand:
		return "expand"
	default:
		return "set"
	}
}

func describeEnv(rules []config.EnvVar) []envDetails {
	items := make([]envDetails, len(rules))
	for i, v := range rules {
		items[i] = envDetails{Name: v.Name, Action: envAction(v)}
		if !v.Unset {
			items[i].Value = &rules[i].Value
		}
	}
	return items
}

func envInfoText(items []envDetails) string {
	if len(items) == 0 {
		return i18n.Text().CLIInheritedEnvironment
	}
	lines := make([]string, len(items))
	for i, item := range items {
		lines[i] = item.Action + " " + item.Name
		if item.Value != nil {
			lines[i] += "=" + singleLine(*item.Value)
		}
	}
	return strings.Join(lines, "\n")
}

// Import previews and get summaries deliberately omit saved values.
func envPreview(items []envDetails) string {
	if len(items) == 0 {
		return i18n.Text().CLIInheritedEnvironment
	}
	lines := make([]string, len(items))
	for i, item := range items {
		lines[i] = item.Name + " (" + item.Action + ")"
	}
	return strings.Join(lines, "\n")
}

func listEnv(out io.Writer, c config.Config) error {
	for _, v := range c.Environment {
		if _, err := fmt.Fprintf(out, "env\t%s\t%s\n", v.Name, envAction(v)); err != nil {
			return err
		}
	}
	return nil
}

func getEnvValue(out io.Writer, c config.Config, name string) error {
	v, ok := c.LookupEnv(name)
	if !ok {
		return fmt.Errorf(i18n.Text().CLINoEnvironmentRule, name)
	}
	if v.Unset {
		return fmt.Errorf(i18n.Text().CLIUnsetVariable, name)
	}
	_, err := fmt.Fprintln(out, v.Value)
	return err
}
