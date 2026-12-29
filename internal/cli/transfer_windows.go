package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/i18n"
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
			err = errors.New(i18n.Text().CLIExportExists)
		}
		return fmt.Errorf(i18n.Text().CLIExportError, r.File, err)
	}
	_, err = fmt.Fprintf(out, i18n.Text().CLIExportSuccess, t.Name, r.File)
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
	action, success := i18n.Text().CLICreate, i18n.Text().CLIImportCreated
	if r.Replace {
		action, success = i18n.Text().CLIReplace, i18n.Text().CLIImportReplaced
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
		if _, err := fmt.Fprintln(out, i18n.Text().CLIPreviewAdvisory); err != nil {
			return err
		}
		return report.writeText(out, true)
	}
	_, err = fmt.Fprintf(out, success, task.Name)
	return err
}

func previewImport(out io.Writer, t scheduler.Task, action string) error {
	item := describeTask(t)
	m := i18n.Text()
	rows := detailRows{
		{m.CLIPreview, fmt.Sprintf(m.CLIPreviewAction, action)},
		{m.CLITaskName, item.Name},
		{m.CLITaskDescription, cmp.Or(singleLine(item.Description), m.CLINone)},
		{m.CLIStartAtLogon, t.Config.AutostartText()},
		{m.CLIExecutable, item.Executable},
		{m.CLIArguments, fmt.Sprintf(m.CLIArgumentCount, len(item.Arguments))},
		{m.CLIWorkingDirectory, item.WorkingDirectory},
		{m.CLIEnvironment, envPreview(item.Environment)},
		{m.CLIStdin, item.Stdin},
		{m.CLIStdout, item.Stdout},
		{m.CLIStderr, item.Stderr},
	}
	rows = append(rows, item.policyRows()...)
	rows = append(rows, [2]string{m.CLISupervisorPath, item.Supervisor}, [2]string{m.CLITaskPath, item.TaskPath})
	_, err := io.WriteString(out, rows.text(""))
	return err
}
