package desktop

import (
	"slices"

	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type checkDialog struct {
	window              *mygo.Window
	tasks               []scheduler.Task
	report              core.AllReport
	loading, issuesOnly bool
	err                 error
	rows                []core.TaskCheck
	selected            int
	list                ui.ListState
}

func (m *manager) openChecks() {
	m.editing = true
	d := &checkDialog{selected: -1}
	d.window = mygo.NewWindow(mygo.WindowOptions{
		Title: "检查全部任务", Parent: m.window, Modal: true, DisableMinimize: true, SkipTaskbar: true,
		Width: 760, Height: 442, MinWidth: 550, MinHeight: 288,
		Content: ui.View(func(c *ui.Context) {
			applyTheme(c, isModern())
			switch d.content(c) {
			case "refresh":
				d.window.Update(d.start)
			case "close":
				d.window.Update(d.window.Close)
			case "open":
				row := d.rows[d.selected]
				i := slices.IndexFunc(d.tasks, func(task scheduler.Task) bool { return task.Name == row.Name })
				if i >= 0 {
					checked := d.tasks[i]
					d.window.Update(func() {
						if d.window.IsDestroyed() {
							return
						}
						d.window.Destroy()
						m.refreshThen(checked.Name, func() { m.showCheck(checked, row) })
					})
				}
			}
		}),
	})
	d.window.OnClosed(func() {
		m.editing = false
		m.window.Invalidate()
	})
	d.start()
}

// The main window stops polling while a modal dialog is open. Verify the
// freshly enumerated task before showing any paths from an earlier check.
func (m *manager) showCheck(checked scheduler.Task, row core.TaskCheck) {
	t := m.current()
	if t.Name != checked.Name {
		m.message = "任务已不存在或无法读取，请重新检查"
		return
	}
	m.page = detailCheck
	if !t.SameDefinition(checked) || t.State != checked.State {
		m.message = "任务已变化，请重新检查"
		return
	}
	if t.Active() {
		row = row.WithRuntime(m.instances[t.Name])
	}
	m.checks, m.checkRuntime, m.message = row.Checks, true, ""
}

func (d *checkDialog) start() {
	if d.loading || d.window.IsDestroyed() {
		return
	}
	d.loading = true
	go func() {
		tasks, warnings, err := loadTasks()
		report := core.CheckAll(tasks, len(warnings))
		d.window.Update(func() {
			if d.window.IsDestroyed() {
				return
			}
			d.loading, d.tasks, d.err, d.report = false, tasks, err, report
			d.filter()
		})
	}()
}

func (d *checkDialog) filter() {
	prefer := ""
	if d.selected >= 0 && d.selected < len(d.rows) {
		prefer = d.rows[d.selected].Name
	}
	d.rows = d.rows[:0]
	d.selected = -1
	for _, row := range d.report.Tasks {
		if d.issuesOnly && row.Level == "ok" {
			continue
		}
		if d.selected < 0 || row.Name == prefer {
			d.selected = len(d.rows)
		}
		d.rows = append(d.rows, row)
	}
	d.list.Selected = &d.selected
	d.list.Label = func(i int) string { return d.rows[i].Name }
	if d.selected >= 0 {
		d.list.ScrollIntoView(d.selected)
	}
}

func (d *checkDialog) content(c *ui.Context) string {
	t := c.Theme()
	action := ""
	ui.Column(c).Fill().Padding(12, 14).Gap(12).Children(func() {
		ui.Row(c).FillWidth().Gap(10).Shrink(0).Children(func() {
			summary := d.report.Summary()
			switch {
			case d.loading:
				summary = "正在检查全部任务…"
			case d.err != nil:
				summary = "无法读取任务列表"
			}
			ui.Text(c, summary).Grow(1).Basis(0)
			if ui.Checkbox(c, &d.issuesOnly, "仅显示异常和提示").Disabled(d.loading || d.err != nil).Changed() {
				d.filter()
			}
		})
		ui.Column(c).Grow(1).FillWidth().Background(paper(c)).Border(1, t.Border).Radius(t.Radius).Children(func() {
			switch {
			case d.loading:
				ui.Text(c, "正在检查运行条件和配置状态…").Padding(14).TextColor(t.TextMuted)
			case d.err != nil:
				ui.Scroll(c).Fill().Padding(14).Children(func() {
					ui.Text(c, d.err.Error()).Selectable().TextColor(t.Danger)
				})
			case len(d.report.Tasks) == 0:
				ui.Text(c, "没有可检查的任务").Padding(14).TextColor(t.TextMuted)
			case len(d.rows) == 0:
				ui.Text(c, "没有异常或提示").Padding(14).TextColor(t.TextMuted)
			default:
				if d.table(c) {
					action = "open"
				}
			}
		})
		ui.Row(c).FillWidth().Shrink(0).Gap(8).Children(func() {
			if ui.Button(c, "重新检查").Height(30).Disabled(d.loading).Tooltip("F5").Clicked() || (!d.loading && c.Shortcut(0, ui.KeyF5)) {
				action = "refresh"
			}
			valid := !d.loading && d.err == nil && d.selected >= 0 && d.selected < len(d.rows)
			ui.Spacer(c)
			if ui.PrimaryButton(c, "查看任务").Height(30).Width(88).Disabled(!valid).Tooltip("双击任务或按 Enter 查看运行检查").Clicked() {
				action = "open"
			}
			if ui.Button(c, "关闭").Height(30).Width(78).Clicked() || c.Shortcut(0, ui.KeyEscape) {
				action = "close"
			}
		})
	})
	return action
}

func (d *checkDialog) table(c *ui.Context) bool {
	t := c.Theme()
	width, _ := c.Size()
	nameWidth := min(240, width*0.25)
	ui.Row(c).FillWidth().Padding(8, 12).Gap(12).Shrink(0).Children(func() {
		ui.Text(c, "任务名称").Width(nameWidth).TextColor(t.TextMuted)
		ui.Text(c, "检查结果").Width(68).TextColor(t.TextMuted)
		ui.Text(c, "说明").TextColor(t.TextMuted)
	})
	ui.Divider(c)
	list := ui.List(c, &d.list, len(d.rows)).Grow(1).FillWidth().Label("检查结果列表").AutoFocus()
	list.Rows(func(row ui.ListRow) {
		c := row.Context
		item := d.rows[row.Index]
		r := ui.Row(c).FillWidth().Padding(8, 12).Gap(12)
		text, level := t.Text, checkColor(c, item.Level)
		switch {
		case row.Selected():
			if t.Radius > 0 && !c.Preferences().HighContrast {
				r.Background(t.SurfacePressed)
			} else {
				r.Background(t.Accent)
				text, level = t.AccentText, t.AccentText
			}
		case r.Hovered():
			r.Background(t.SurfaceHover)
		}
		r.Children(func() {
			ui.Text(c, item.Name).Width(nameWidth).SingleLine().Tooltip(item.Name).TextColor(text)
			ui.Text(c, item.LevelText()).Width(68).TextColor(level)
			if summary := item.Summary(); summary != "" {
				ui.Text(c, summary).Grow(1).Basis(0).TextColor(text)
			}
		})
	})
	return list.Submitted() && d.selected >= 0 && d.selected < len(d.rows)
}

func checkColor(c *ui.Context, level string) ui.Color {
	t := c.Theme()
	switch level {
	case "ok":
		return t.Success
	case "warning":
		return t.Warning
	case "error":
		return t.Danger
	default:
		return t.Accent
	}
}
