package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/amorphobia/backrun/internal/scheduler"
	"golang.org/x/sys/windows"
)

type taskInfo struct {
	Name             string       `json:"name"`
	Description      string       `json:"description"`
	State            string       `json:"state"`
	Autostart        bool         `json:"autostart"`
	Executable       string       `json:"executable"`
	Arguments        []string     `json:"arguments"`
	WorkingDirectory string       `json:"workingDirectory"`
	Environment      []envSummary `json:"environment"`
	Stdin            string       `json:"stdin"`
	Stdout           string       `json:"stdout"`
	Stderr           string       `json:"stderr"`
	Restart          string       `json:"restart"`
	RestartDelay     string       `json:"restartDelay"`
	LastRun          *string      `json:"lastRun"`
	LastResult       *uint32      `json:"lastResult"`
	Supervisor       string       `json:"supervisor"`
	TaskPath         string       `json:"taskPath"`
}

func historyText(t scheduler.Task) (string, string) {
	result := "未知"
	if t.LastResult != nil {
		result = fmt.Sprintf("%d (0x%08X)", *t.LastResult, *t.LastResult)
	}
	return cmp.Or(t.LastRun, "未知"), result
}

func argumentText(args []string) string {
	if len(args) == 0 {
		return "（无）"
	}
	// ComposeCommandLine treats its first argument as the program name.
	// Here every element is a target argument, including the first one.
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = windows.EscapeArg(arg)
	}
	return strings.Join(quoted, " ")
}

func describeTask(t scheduler.Task) taskInfo {
	// Resolve defaults and retain saved values exactly as get would.
	values := make(map[string]string)
	for _, setting := range t.Config.Settings() {
		values[setting.Key] = setting.Value
	}
	return taskInfo{
		Name: t.Name, Description: t.Config.Description, State: t.State, Autostart: t.Config.Autostart,
		Executable: t.Config.Executable, Arguments: t.Config.Arguments, WorkingDirectory: values["working-directory"],
		Environment: summarizeEnv(t.Config),
		Stdin:       values["stdin"], Stdout: values["stdout"], Stderr: values["stderr"],
		Restart: values["restart"], RestartDelay: values["restart-delay"],
		LastResult: t.LastResult, Supervisor: t.Command, TaskPath: scheduler.TaskPath(t.Name),
	}
}

func info(out io.Writer, t scheduler.Task, asJSON bool) error {
	item := describeTask(t)
	if asJSON {
		if item.Arguments == nil {
			item.Arguments = []string{}
		}
		if t.LastRun != "" {
			// Task Scheduler supplies local wall time without a UTC offset.
			local := strings.Replace(t.LastRun, " ", "T", 1)
			item.LastRun = &local
		}
		return json.NewEncoder(out).Encode(item)
	}
	last, result := historyText(t)
	_, err := fmt.Fprintf(out, `任务名称    %s
任务说明    %s
任务状态    %s
登录自启    %t

程序路径    %s
启动参数    %s
工作目录    %s
环境变量    %s

标准输入    %s
标准输出    %s
标准错误    %s

重启策略    %s
重启延迟    %s

上次运行    %s
上次结果    %s

监管程序    %s
计划任务    %s
`, item.Name, cmp.Or(singleLine(item.Description), "（无）"), item.State, item.Autostart,
		item.Executable, argumentText(item.Arguments), item.WorkingDirectory, envText(item.Environment),
		item.Stdin, item.Stdout, item.Stderr, item.Restart, item.RestartDelay,
		last, result, item.Supervisor, item.TaskPath)
	return err
}
