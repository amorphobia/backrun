package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
)

// Summaries deliberately have no value field. Only an explicit single-name
// lookup can reveal a saved value; it never reads the caller's environment.
type envSummary struct {
	Name   string `json:"name"`
	Action string `json:"action"`
}

func summarizeEnv(c config.Config) []envSummary {
	items := make([]envSummary, 0, len(c.Environment))
	for _, v := range c.Environment {
		action := "set"
		switch {
		case v.Unset:
			action = "unset"
		case v.Expand:
			action = "expand"
		}
		items = append(items, envSummary{Name: v.Name, Action: action})
	}
	return items
}

func envText(items []envSummary) string {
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
	for _, item := range summarizeEnv(c) {
		if _, err := fmt.Fprintf(out, "env\t%s\t%s\n", item.Name, item.Action); err != nil {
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
