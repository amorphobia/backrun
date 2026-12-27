package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"

	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/version"
)

func printVersion(out io.Writer) error {
	revision, modified := version.Revision()
	if revision == "" {
		revision = "未知"
	} else if modified {
		revision += "（构建时有未提交的改动）"
	}
	_, err := fmt.Fprintf(out, "Backrun %s\nGit 提交    %s\n构建平台    %s/%s\nGo 版本     %s\n",
		version.Number, revision, runtime.GOOS, runtime.GOARCH, runtime.Version())
	return err
}

type checkReport struct {
	Name     string             `json:"name"`
	Checks   []core.CheckResult `json:"checks"`
	Errors   int                `json:"errors"`
	Warnings int                `json:"warnings"`
}

func inspectTask(t scheduler.Task, preview bool) (checkReport, error) {
	results, err := core.Check(t, preview)
	if err != nil {
		return checkReport{}, err
	}
	report := checkReport{Name: t.Name, Checks: results}
	for _, item := range results {
		switch item.Level {
		case "error":
			report.Errors++
		case "warning":
			report.Warnings++
		}
	}
	return report, nil
}

func (r checkReport) writeText(out io.Writer, issuesOnly bool) error {
	labels := map[string]string{
		"definition": "任务定义", "supervisor": "监管程序", "executable": "目标程序",
		"working-directory": "工作目录", "stdin": "标准输入", "stdout": "标准输出", "stderr": "标准错误",
	}
	levels := map[string]string{"ok": "正常", "warning": "警告", "error": "错误"}
	for _, item := range r.Checks {
		if issuesOnly && item.Level == "ok" {
			continue
		}
		detail := item.Message
		if item.Path != "" {
			detail = singleLine(item.Path) + "  " + detail
		}
		if _, err := fmt.Fprintf(out, "[%s]  %s    %s\n", levels[item.Level], labels[item.Key], detail); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(out, "检查完成，%d 个错误，%d 个警告。\n", r.Errors, r.Warnings)
	return err
}

func check(out io.Writer, t scheduler.Task, asJSON bool) error {
	report, err := inspectTask(t, false)
	if err != nil {
		return err
	}
	if asJSON {
		err = json.NewEncoder(out).Encode(report)
	} else if _, err = fmt.Fprintf(out, "任务名称    %s\n\n", report.Name); err == nil {
		err = report.writeText(out, false)
	}
	if err != nil {
		return err
	}
	if report.Errors != 0 {
		return fmt.Errorf("任务 %q 的运行条件检查未通过", report.Name)
	}
	return nil
}
