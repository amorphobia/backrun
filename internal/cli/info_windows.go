package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/winargs"
)

// status exposes only scheduler state and live instance details, never the
// target's command line, files or environment.
type taskStatus struct {
	Name           string            `json:"name"`
	State          string            `json:"state"`
	Autostart      bool              `json:"autostart"`
	AutostartDelay string            `json:"autostartDelay"`
	LastRun        *string           `json:"lastRun"`
	LastResult     *uint32           `json:"lastResult"`
	Runtime        *instance.Details `json:"runtime"`
}

type taskInfo struct {
	taskStatus
	Description       string       `json:"description"`
	Executable        string       `json:"executable"`
	Arguments         []string     `json:"arguments"`
	WorkingDirectory  string       `json:"workingDirectory"`
	Environment       []envDetails `json:"environment"`
	Stdin             string       `json:"stdin"`
	Stdout            string       `json:"stdout"`
	Stderr            string       `json:"stderr"`
	Restart           string       `json:"restart"`
	RestartDelay      string       `json:"restartDelay"`
	RestartMaxDelay   string       `json:"restartMaxDelay"`
	RestartLimit      uint64       `json:"restartLimit"`
	RestartResetAfter string       `json:"restartResetAfter"`
	StopMethod        string       `json:"stopMethod"`
	StopTimeout       string       `json:"stopTimeout"`
	Supervisor        string       `json:"supervisor"`
	TaskPath          string       `json:"taskPath"`
}

func describeStatus(t scheduler.Task) taskStatus {
	s := taskStatus{
		Name: t.Name, State: t.State, LastResult: t.LastResult,
		Autostart: t.Config.Autostart, AutostartDelay: config.FormatAutostartDelay(t.Config.AutostartDelay),
	}
	if t.LastRun != "" {
		// Task Scheduler supplies local wall time without a UTC offset.
		local := strings.Replace(t.LastRun, " ", "T", 1)
		s.LastRun = &local
	}
	return s
}

func historyText(t scheduler.Task) (string, string) {
	result := "未知"
	if t.LastResult != nil {
		result = fmt.Sprintf("%d (0x%08X)", *t.LastResult, *t.LastResult)
	}
	return cmp.Or(t.LastRun, "未知"), result
}

func argumentText(args []string) string {
	return cmp.Or(winargs.Format(args), "（无）")
}

func runtimeText(t scheduler.Task, d *instance.Details, sep string) string {
	var b strings.Builder
	row := func(label string, value any) { fmt.Fprintf(&b, "%s%s%v\n", label, sep, value) }
	if d == nil {
		if t.Active() {
			row("运行实例", "未知")
			row("配置状态", "未知")
		}
		return b.String()
	}
	row("运行阶段", d.PhaseText())
	row("监管进程", fmt.Sprintf("PID %d", d.SupervisorPID))
	row("监管版本", singleLine(d.BuildText()))
	if d.VersionState == instance.VersionDifferent {
		row("当前版本", singleLine(instance.CurrentBuildText()))
		row("版本状态", "运行中的监管器版本不同")
	}
	row("配置状态", d.ConfigText())
	if d.StopMethod != "" {
		stop := singleLine(d.StopMethod)
		if d.StopMethod != "force" && d.StopTimeout != "" {
			stop += "，总超时 " + singleLine(d.StopTimeout)
		}
		row("实例停止策略", stop)
	}
	if d.ProcessPID != nil {
		row("目标进程", fmt.Sprintf("PID %d", *d.ProcessPID))
	}
	round := "本轮"
	if d.Phase == instance.Waiting {
		round = "上轮"
	}
	row(round+"启动", d.StartedAt.Local().Format(time.DateTime))
	row(round+"时长", d.UptimeText())
	row("自动重启", fmt.Sprintf("%d 次", d.RestartCount))
	if consecutive := d.ConsecutiveText(); consecutive != "" {
		row("连续重启", consecutive)
	}
	if d.Phase == instance.Waiting && d.RestartDelay != "" {
		row("本次延迟", singleLine(d.RestartDelay))
	}
	if d.NextRestartAt != nil {
		row("下次重启", d.NextRestartAt.Local().Format(time.DateTime))
	}
	return b.String()
}

func status(out io.Writer, t scheduler.Task, asJSON bool) error {
	s := describeStatus(t)
	s.Runtime = core.Runtime(t)
	if asJSON {
		return json.NewEncoder(out).Encode(s)
	}
	last, result := historyText(t)
	_, err := fmt.Fprintf(out, "任务\t%s\n调度器状态\t%s\n登录自启\t%s\n上次运行\t%s\n上次结果\t%s\n%s",
		s.Name, s.State, t.Config.AutostartText(), last, result, runtimeText(t, s.Runtime, "\t"))
	return err
}

func describeTask(t scheduler.Task) taskInfo {
	// Resolve defaults and retain saved values exactly as get would.
	values := make(map[string]string)
	for _, setting := range t.Config.Settings() {
		values[setting.Key] = setting.Value
	}
	return taskInfo{
		taskStatus: describeStatus(t), Description: t.Config.Description,
		Executable: t.Config.Executable, Arguments: t.Config.Arguments, WorkingDirectory: values["working-directory"],
		Environment: describeEnv(t.Config.Environment),
		Stdin:       values["stdin"], Stdout: values["stdout"], Stderr: values["stderr"],
		Restart: values["restart"], RestartDelay: values["restart-delay"],
		RestartMaxDelay: values["restart-max-delay"], RestartLimit: t.Config.Limit(),
		RestartResetAfter: values["restart-reset-after"],
		StopMethod:        values["stop-method"], StopTimeout: values["stop-timeout"],
		Supervisor: t.Command, TaskPath: scheduler.TaskPath(t.Name),
	}
}

func (item taskInfo) policyText() string {
	limit := "不限"
	if item.RestartLimit != 0 {
		limit = fmt.Sprintf("%d 次", item.RestartLimit)
	}
	timeout := item.StopTimeout
	if item.StopMethod == "force" {
		timeout += "（直接终止时不使用）"
	}
	return fmt.Sprintf(`重启策略    %s
重启延迟    %s
最大延迟    %s
重启上限    %s
稳定时长    %s
停止方式    %s
停止超时    %s`, item.Restart, item.RestartDelay, cmp.Or(item.RestartMaxDelay, "未设置（固定延迟）"), limit,
		item.RestartResetAfter, item.StopMethod, timeout)
}

func info(out io.Writer, t scheduler.Task, asJSON bool) error {
	item := describeTask(t)
	item.Runtime = core.Runtime(t)
	if asJSON {
		if item.Arguments == nil {
			item.Arguments = []string{}
		}
		return json.NewEncoder(out).Encode(item)
	}
	last, result := historyText(t)
	_, err := fmt.Fprintf(out, `任务名称    %s
任务说明    %s
任务状态    %s
登录自启    %s

程序路径    %s
启动参数    %s
工作目录    %s
环境变量    %s

标准输入    %s
标准输出    %s
标准错误    %s

%s

上次运行    %s
上次结果    %s

监管程序    %s
计划任务    %s
%s`, item.Name, cmp.Or(singleLine(item.Description), "（无）"), item.State, t.Config.AutostartText(),
		item.Executable, argumentText(item.Arguments), item.WorkingDirectory, envInfoText(item.Environment),
		item.Stdin, item.Stdout, item.Stderr, item.policyText(),
		last, result, item.Supervisor, item.TaskPath, runtimeText(t, item.Runtime, "    "))
	return err
}
