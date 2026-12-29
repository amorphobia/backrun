package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/logfile"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/winargs"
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

func singleLine(value string) string {
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return strconv.Quote(value)
	}
	return value
}

func printEvents(out io.Writer, entries []eventlog.Entry, r Request) error {
	// Read has already selected the newest matching entries, newest first.
	if !r.Reverse {
		slices.Reverse(entries)
	}
	if r.JSON {
		if entries == nil {
			entries = []eventlog.Entry{}
		}
		return json.NewEncoder(out).Encode(entries)
	}
	if len(entries) == 0 {
		_, err := fmt.Fprintln(out, "未找到匹配的 Backrun 事件记录")
		return err
	}
	if _, err := fmt.Fprintln(out, "事件时间（本地）\t级别\tID\t来源\t详情"); err != nil {
		return err
	}
	for _, e := range entries {
		source := "程序"
		if e.Scope == "task" {
			source = "任务 · " + singleLine(e.Name)
		}
		if _, err := fmt.Fprintf(out, "%s\t%s\t%d\t%s\t%s\n", e.Time.Local().Format(time.DateTime),
			e.LevelText(), e.ID, source, singleLine(e.Message)); err != nil {
			return err
		}
	}
	return nil
}

func get(out io.Writer, c config.Config, key string) error {
	switch key {
	case "env":
		return listEnv(out, c)
	case "arguments":
		_, err := fmt.Fprintln(out, winargs.Format(c.Arguments))
		return err
	}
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
		if _, err := fmt.Fprintf(out, "%s\t%s\n", s.Key, singleLine(s.Value)); err != nil {
			return err
		}
	}
	return listEnv(out, c)
}

func Execute(r Request, in io.Reader, out, diag io.Writer) error {
	if r.Command == "version" {
		return printVersion(out)
	}
	// Event history remains available even after a task is removed.
	if r.Command == "events" {
		entries, err := eventlog.Read(eventlog.Query{Name: r.Name, System: r.System, Limit: r.Limit})
		if err != nil {
			return err
		}
		return printEvents(out, entries, r)
	}
	// Finish reading the XML (possibly from another Backrun process)
	// before opening the scheduler or taking the management lock.
	if r.Command == "import" {
		return importTask(r, in, out)
	}
	operation := r.Command
	if r.Command == "stop" && r.Force {
		// Allow a forced stop to interrupt another client's graceful wait.
		operation = "force-stop"
	}
	s, err := core.Open(operation, r.Name)
	if err != nil {
		return err
	}
	if r.Command == "list" || r.Command == "check" && r.All {
		tasks, warnings, err := s.List()
		s.Close()
		if err != nil {
			return err
		}
		for _, w := range warnings {
			fmt.Fprintln(diag, "跳过:", w)
		}
		if r.Command == "check" {
			return printCheckAll(out, core.CheckAll(tasks, len(warnings)), r.JSON)
		}
		return list(out, tasks, r.JSON)
	}
	if r.Command == "log" {
		t, err := s.Get(r.Name)
		// A terminal editor can block until the user exits. Release COM first.
		s.Close()
		if err != nil {
			return err
		}
		path, stream, err := logfile.Select(t.Config, r.Stream)
		if err != nil {
			return err
		}
		if d := core.Runtime(t); d != nil && slices.Contains(d.ChangedKeys, stream) {
			fmt.Fprintf(diag, "提示：%s 的路径待重启生效。将打开已保存的路径，当前实例可能仍在写入旧文件。\n", stream)
		}
		return logfile.OpenCLI(path, r.GUI)
	}
	defer s.Close()
	switch r.Command {
	case "check":
		t, err := s.Get(r.Name)
		if err != nil {
			return err
		}
		return check(out, t, r.JSON)
	case "export":
		t, err := s.Get(r.Name)
		if err != nil {
			return err
		}
		return exportTask(r, t, out)
	case "repair":
		results, warnings, err := s.Repair(r.Name, r.DryRun, r.Rebind)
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
		if r.Key == "env" && r.Env.Name != "" {
			return getEnvValue(out, t.Config, r.Env.Name)
		}
		return get(out, t.Config, r.Key)
	case "set", "reset":
		if config.IsEnvKey(r.Key) {
			if err := s.ConfigureEnv(r.Name, r.Env, r.Command == "reset"); err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "已更新 %s 的环境变量配置\n", r.Name)
			return err
		}
		if r.Key == "arguments" {
			err = s.ConfigureArguments(r.Name, r.Config.Arguments)
		} else {
			var value *string
			if r.Command == "set" {
				value = &r.Value
			}
			err = s.Configure(r.Name, r.Key, value)
		}
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "已更新 %s 的 %s\n", r.Name, r.Key)
		return err
	case "start", "stop", "restart":
		control := s.Control
		if r.Force {
			control = s.ControlForce
		}
		message, err := control(r.Name, r.Command)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s: %s\n", r.Name, message)
	case "status", "info":
		t, err := s.Get(r.Name)
		if err != nil {
			return err
		}
		if r.Command == "info" {
			return info(out, t, r.JSON)
		}
		return status(out, t, r.JSON)
	case "add":
		if err := s.Add(r.Name, r.Config); err != nil {
			return err
		}
		fmt.Fprintf(out, "已注册 %s\n", r.Name)
	case "copy":
		if err := s.Copy(r.Name, r.NewName, r.Config.Autostart); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "已将任务 %s 复制为 %s，启动前请核对副本的工作目录和文件路径\n", r.Name, r.NewName)
		return err
	case "rename":
		if err := s.Rename(r.Name, r.NewName); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "已将任务 %s 重命名为 %s\n", r.Name, r.NewName)
		return err
	case "remove":
		if err := s.Remove(r.Name); err != nil {
			return err
		}
		fmt.Fprintf(out, "已删除任务 %s，用户文件已保留\n", r.Name)
	default:
		return errors.New("未知操作")
	}
	return nil
}
