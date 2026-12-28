package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/taskfile"
)

func exportTask(r Request, t scheduler.Task, out io.Writer) error {
	data, err := config.EncodeExport(t.Name, t.Config)
	if err != nil {
		return err
	}
	if r.File == "-" {
		_, err = out.Write(data)
		return err
	}
	if err := taskfile.Write(r.File, data, r.Force); err != nil {
		if !r.Force && errors.Is(err, os.ErrExist) {
			err = errors.New("文件已存在，如需覆盖请使用 --force")
		}
		return fmt.Errorf("导出到 %q 失败: %w", r.File, err)
	}
	_, err = fmt.Fprintf(out, "已将 %s 导出到 %s\n", t.Name, r.File)
	return err
}

func importTask(r Request, in io.Reader, out io.Writer) error {
	name, c, err := taskfile.Read(r.File, in)
	if err != nil {
		return err
	}
	task, err := core.Import(cmp.Or(r.Name, name), c, r.Replace, r.DryRun)
	if err != nil {
		return err
	}
	action := "新建"
	if r.Replace {
		action = "替换"
	}
	if r.DryRun {
		if err := previewImport(out, task, action); err != nil {
			return err
		}
		// Files may be deployed after registration. Keep runtime findings
		// advisory, distinct from definition errors and task conflicts.
		report, err := inspectTask(task, true)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintln(out, "\n运行条件（仅供参考，不影响导入）"); err != nil {
			return err
		}
		return report.writeText(out, true)
	}
	_, err = fmt.Fprintf(out, "已%s任务 %s\n", action, task.Name)
	return err
}

func previewImport(out io.Writer, t scheduler.Task, action string) error {
	item := describeTask(t)
	_, err := fmt.Fprintf(out, `导入预览    将%s任务（未写入）
任务名称    %s
任务说明    %s
登录自启    %t
程序路径    %s
启动参数    %d 个
工作目录    %s
环境变量    %s
标准输入    %s
标准输出    %s
标准错误    %s
重启策略    %s
重启延迟    %s
监管程序    %s
计划任务    %s
`, action, item.Name, cmp.Or(singleLine(item.Description), "（无）"), item.Autostart,
		item.Executable, len(item.Arguments), item.WorkingDirectory, envPreview(item.Environment),
		item.Stdin, item.Stdout, item.Stderr, item.Restart, item.RestartDelay,
		item.Supervisor, item.TaskPath)
	return err
}
