package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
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
		return "继承，无自定义规则"
	}
	lines := make([]string, len(items))
	for i, item := range items {
		lines[i] = item.Action + " " + item.Name
		if item.Value != nil {
			lines[i] += "=" + singleLine(*item.Value)
		}
	}
	return strings.Join(lines, "\n            ")
}

// Import previews and get summaries deliberately omit saved values.
func envPreview(items []envDetails) string {
	if len(items) == 0 {
		return "继承，无自定义规则"
	}
	lines := make([]string, len(items))
	for i, item := range items {
		lines[i] = item.Name + " (" + item.Action + ")"
	}
	return strings.Join(lines, "\n            ")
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
		return fmt.Errorf("环境变量 %q 没有任务规则，按默认方式继承", name)
	}
	if v.Unset {
		return fmt.Errorf("环境变量 %q 已屏蔽，没有可读取的值", name)
	}
	_, err := fmt.Fprintln(out, v.Value)
	return err
}
