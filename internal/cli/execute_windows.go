package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/scheduler"
)

type summary struct {
	Name       string  `json:"name"`
	State      string  `json:"state"`
	Autostart  bool    `json:"autostart"`
	LastRun    string  `json:"lastRun,omitempty"`
	LastResult *uint32 `json:"lastResult"`
}

func list(out io.Writer, tasks []scheduler.Task, asJSON bool) error {
	items := make([]summary, 0, len(tasks))
	for _, t := range tasks {
		items = append(items, summary{t.Name, t.State, t.Config.Autostart, t.LastRun, t.LastResult})
	}
	if asJSON {
		return json.NewEncoder(out).Encode(items)
	}
	if _, err := fmt.Fprintln(out, "名称\t状态\t登录自启"); err != nil {
		return err
	}
	for _, t := range items {
		if _, err := fmt.Fprintf(out, "%s\t%s\t%t\n", t.Name, t.State, t.Autostart); err != nil {
			return err
		}
	}
	return nil
}

func get(out io.Writer, c config.Config, key string) error {
	if key != "" {
		value, err := c.Get(key)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, value)
		return err
	}
	for _, s := range c.Settings() {
		if s.IsDefault {
			continue
		}
		// Keep multi-line descriptions in a single row.
		if strings.ContainsAny(s.Value, "\t\r\n") {
			s.Value = strconv.Quote(s.Value)
		}
		if _, err := fmt.Fprintf(out, "%s\t%s\n", s.Key, s.Value); err != nil {
			return err
		}
	}
	return nil
}

func Execute(r Request, out, diag io.Writer) error {
	s, err := core.Open(r.Command, r.Name)
	if err != nil {
		return err
	}
	defer s.Close()
	switch r.Command {
	case "repair":
		results, warnings, err := s.Repair()
		if err != nil {
			return err
		}
		for _, w := range warnings {
			fmt.Fprintln(diag, "跳过:", w)
		}
		if len(results) == 0 {
			fmt.Fprintln(out, "未找到可管理的任务")
		}
		var failures []error
		for _, item := range results {
			if item.Err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", item.Name, item.Err))
				continue
			}
			fmt.Fprintf(out, "%s: %s\n", item.Name, item.Message)
		}
		return errors.Join(failures...)
	case "get":
		t, err := s.Get(r.Name)
		if err != nil {
			return err
		}
		return get(out, t.Config, r.Key)
	case "set", "reset":
		var value *string
		if r.Command == "set" {
			value = &r.Value
		}
		if err := s.Configure(r.Name, r.Key, value); err != nil {
			return err
		}
		fmt.Fprintf(out, "已更新 %s 的 %s\n", r.Name, r.Key)
	case "start", "stop", "restart":
		message, err := s.Control(r.Name, r.Command)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s: %s\n", r.Name, message)
	case "status":
		t, err := s.Get(r.Name)
		if err != nil {
			return err
		}
		last, result := t.LastRun, "未知"
		if last == "" {
			last = "未知"
		}
		if t.LastResult != nil {
			result = fmt.Sprintf("%d (0x%08X)", *t.LastResult, *t.LastResult)
		}
		fmt.Fprintf(out, "任务\t%s\n调度器状态\t%s\n登录自启\t%t\n上次运行\t%s\n上次结果\t%s\n", t.Name, t.State, t.Config.Autostart, last, result)
	case "add":
		if err := s.Add(r.Name, r.Config); err != nil {
			return err
		}
		fmt.Fprintf(out, "已注册 %s\n", r.Name)
	case "remove":
		if err := s.Remove(r.Name); err != nil {
			return err
		}
		fmt.Fprintf(out, "已删除任务 %s，用户文件已保留\n", r.Name)
	case "list":
		tasks, warnings, err := s.List()
		if err != nil {
			return err
		}
		for _, w := range warnings {
			fmt.Fprintln(diag, "跳过:", w)
		}
		return list(out, tasks, r.JSON)
	default:
		return errors.New("未知操作")
	}
	return nil
}
