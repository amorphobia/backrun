package desktop

import (
	"fmt"
	"os"

	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo/ui"
)

// Many tasks use the same supervisor. Probe distinct paths once on the
// worker, never in a frame. An inaccessible path offers no one-click action.
type supervisorPaths struct {
	exe     string
	actions map[string]string
}

func inspectSupervisors(tasks []scheduler.Task) supervisorPaths {
	exe, err := os.Executable()
	if err != nil {
		return supervisorPaths{}
	}
	p := supervisorPaths{exe: exe, actions: make(map[string]string)}
	for _, t := range tasks {
		if _, seen := p.actions[t.Command]; seen {
			continue
		}
		// An indeterminate path stays unbound in this report. Don't retry
		// it for every other task that happens to use the same location.
		p.actions[t.Command], _ = core.SupervisorAction(t)
	}
	return p
}

func (p supervisorPaths) broken(tasks []scheduler.Task, report core.AllReport) []scheduler.Task {
	var broken []scheduler.Task
	for i, t := range tasks {
		if p.actions[t.Command] != "repair" || i >= len(report.Tasks) || report.Tasks[i].Name != t.Name {
			continue
		}
		for _, r := range report.Tasks[i].Checks {
			if r.Key == "supervisor" && r.Level == "error" && r.Path == t.Command {
				broken = append(broken, t)
				break
			}
		}
	}
	return broken
}

// A path change does not replace a running process. Once the desired path
// is registered, a build mismatch alone must not offer another rebind.
func (m *manager) supervisorPending(task scheduler.Task) bool {
	d := m.instances[task.Name]
	return task.Active() && d != nil && d.VersionState == instance.VersionDifferent &&
		m.paths.exe != "" && task.Command == m.paths.exe
}

func (m *manager) supervisorProperty(c *ui.Context, task scheduler.Task) {
	msg := i18n.Text()
	action := m.paths.actions[task.Command]
	if action == "" {
		property(c, msg.GUISupervisor, task.Command)
		if m.supervisorPending(task) {
			ui.Text(c, msg.GUIRepairNext).TextColor(c.Theme().TextMuted).FillWidth().Padding(0, 0, 5, labelWidth(c, 82)+8)
		}
		return
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Padding(6, 0).Children(func() {
		ui.Text(c, msg.GUISupervisor).Width(labelWidth(c, 82)).Shrink(0).TextColor(c.Theme().TextMuted)
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, task.Command).FillWidth().Selectable()
			notice := msg.GUIRepairMissing
			if action == "rebind" {
				notice = msg.GUIRepairOther
			}
			ui.Text(c, notice).FillWidth().TextColor(c.Theme().Warning)
		})
		m.pathButton(c, task, action)
	})
	property(c, msg.GUIRepairTarget, m.paths.exe)
}

func (m *manager) pathButton(c *ui.Context, task scheduler.Task, action string) {
	msg := i18n.Text()
	label := msg.AppRepair
	if action == "rebind" {
		label = msg.AppRebind
	}
	if ui.Button(c, label).Shrink(0).MinHeight(28).Disabled(m.busy != "" || m.refreshing).Tooltip(msg.GUIRepairHint).Clicked() {
		m.dispatch(action, task)
	}
}

// Only touch registrations from the displayed report. Each write revalidates
// both the definition and the path, including changes since the last refresh.
func repairBroken(tasks []scheduler.Task) (string, error) {
	service, err := core.Open("repair", "")
	if err != nil {
		return "", err
	}
	defer service.Close()
	return repairBatch(tasks, service.RepairTask)
}

func repairBatch(tasks []scheduler.Task, apply func(scheduler.Task, string) error) (string, error) {
	var failed int
	var first error
	for _, task := range tasks {
		if err := apply(task, "repair"); err != nil {
			failed++
			if first == nil {
				first = fmt.Errorf("%s · %w", task.Name, err)
			}
		}
	}
	if first != nil {
		return "", fmt.Errorf(i18n.Text().GUIRepairAllFailed, len(tasks)-failed, failed, first)
	}
	return fmt.Sprintf(i18n.Text().GUIRepairAllDone, len(tasks)), nil
}
