package desktop

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/resultcode"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo/ui"
)

const (
	detailOverview = iota
	detailProcess
	detailCheck
	detailEvents
)

func (m *manager) view(c *ui.Context) {
	applyTheme(c, isModern())
	m.content(c)
}

func (m *manager) content(c *ui.Context) {
	// Publish a held snapshot before building any row or detail pane.
	m.applyRefresh()
	if m.busy == "" && !m.editing {
		switch {
		case c.Shortcut(0, ui.KeyF5) && m.menuTask == nil:
			m.dispatch("refresh", scheduler.Task{})
		case c.Shortcut(ui.Ctrl, ui.KeyN) && m.loadErr == nil:
			m.dispatch("add", scheduler.Task{})
		}
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Padding(10, 12, 0, 12).Gap(13).Children(func() {
			m.sidebar(c)
			if selected := m.current(); selected.Name != "" && m.loadErr == nil {
				m.showHistory = false
				m.details(c, selected)
			} else {
				m.empty(c)
			}
		})
		m.statusBar(c)
	})
	// The list has now seen any menu opened in this pass.
	if m.canRefresh() && !m.refreshing && !m.nextRefresh.IsZero() && c.WindowActive() && !c.WindowHidden() {
		if wait := m.nextRefresh.Sub(c.Now()); wait > 0 {
			c.After(wait)
		} else {
			m.refresh("")
		}
	}
}

const newTaskMenuWidth = 24

var newTaskChevron = ui.MustParseSVG([]byte(`<svg viewBox="0 0 12 12">
	<path d="M2 4l4 4 4-4" fill="none" stroke="currentColor" stroke-width="1.5"/>
</svg>`))

func (m *manager) newTaskButton(c *ui.Context, pad float32) {
	msg := i18n.Text()
	t := c.Theme()
	r := t.Radius
	ui.Row(c).Gap(0).AlignItems(ui.Stretch).Shrink(0).Disabled(m.busy != "" || m.loadErr != nil).Children(func() {
		if ui.PrimaryButton(c, msg.GUINew).MinHeight(30).PaddingX(pad).Radius(r, 0, 0, r).Tooltip(msg.GUINewHint).Clicked() {
			m.dispatch("add", scheduler.Task{})
		}
		more := ui.PrimaryButton(c, "").Width(newTaskMenuWidth).Padding(0).Radius(0, r, r, 0).
			Label(msg.GUINewOptions).Tooltip(msg.GUINewOptions)
		if c.WindowActive() {
			more.BorderWidth(0, 0, 0, 1).BorderColor(t.Accent.Mix(t.AccentText, 0.5))
		}
		more.Children(func() { ui.Icon(c, newTaskChevron).Size(12, 12) })
		more.PopoverMenuButton(func(menu *ui.Menu) {
			if menu.Item(msg.GUINewMenu).ID("add").Shortcut(ui.Ctrl, ui.KeyN).Chosen() {
				m.dispatch("add", scheduler.Task{})
			}
			if menu.Item(msg.GUIImport).ID("import").Tooltip(msg.GUIImportHint).Chosen() {
				m.dispatch("import", scheduler.Task{})
			}
		})
	})
}

func (m *manager) sidebar(c *ui.Context) {
	msg := i18n.Text()
	t := c.Theme()
	width, _ := c.Size()
	width = min(320, max(225, width*0.265))
	ui.Column(c).Width(width).Shrink(0).Gap(9).Children(func() {
		// Budget three gaps and a 1-DIP border on each side of each label.
		// Reduce padding before wrapping the two groups at large text sizes.
		const gap = 4
		labels := [...]string{msg.GUINew, msg.GUICheckAll, msg.GUIRefresh}
		const sides = 2 * float32(len(labels))
		space := width - newTaskMenuWidth - 3*gap - sides
		for _, label := range labels {
			w, _ := c.MeasureText(0, ui.Span{Text: label, Size: t.FontSize})
			space -= w
		}
		pad := min(10, max(5, space/sides))
		ui.Row(c).Gap(gap).Wrap().Shrink(0).Children(func() {
			m.newTaskButton(c, pad)
			ui.Spacer(c)
			ui.Row(c).Gap(gap).Shrink(0).Disabled(m.busy != "").Children(func() {
				if ui.Button(c, msg.GUICheckAll).MinHeight(30).PaddingX(pad).Tooltip(msg.GUICheckAllHint).Clicked() {
					m.dispatch("check-all", scheduler.Task{})
				}
				if ui.Button(c, msg.GUIRefresh).MinHeight(30).PaddingX(pad).Disabled(m.menuTask != nil).Tooltip("F5").Clicked() {
					m.dispatch("refresh", scheduler.Task{})
				}
			})
		})
		rail := ui.Column(c).Grow(1).FillWidth()
		if t.Radius == 0 {
			rail.Border(1, t.Border).Background(paper(c))
		}
		// PopoverMenu rebuilds its items only while shown. Keep its original
		// task across passes, and detect dismissal even without a choice.
		previous := m.menuTask
		m.menuTask = nil
		rail.Children(func() {
			ui.Row(c).Height(31).Padding(0, 10).Shrink(0).Children(func() {
				ui.Text(c, msg.GUITaskName).TextColor(t.TextMuted).Grow(1)
				ui.Text(c, msg.GUIStatus).Width(58).TextAlign(ui.Center).TextColor(t.TextMuted)
			})
			if t.Radius == 0 {
				ui.Divider(c)
			}
			if m.loadErr != nil || len(m.tasks) == 0 {
				return
			}
			if m.reveal {
				m.list.ScrollIntoView(m.selected)
				m.reveal = false
			}
			list := ui.List(c, &m.list, len(m.tasks)).Grow(1).FillWidth().Label(msg.GUITaskList)
			list.Rows(func(row ui.ListRow) {
				m.taskRow(row, m.tasks[row.Index], previous)
			})
			if list.Changed() {
				m.selectionChanged()
			}
			if list.Submitted() && m.busy == "" {
				if t := m.current(); t.Name != "" {
					m.dispatch("edit", t)
				}
			}
		})
		if (previous == nil) != (m.menuTask == nil) {
			// The toolbar was built before this pass knew the menu state.
			c.Invalidate()
		}
	})
}

func (m *manager) selectionChanged() {
	m.checks, m.showArgs, m.showEnv = nil, false, false
	m.events.scope = eventsCurrent
}

func (m *manager) taskRow(row ui.ListRow, task scheduler.Task, previous *scheduler.Task) {
	c := row.Context
	t := c.Theme()
	selected := row.Selected()
	nameColor, stateColor := t.Text, t.TextMuted
	if m.isStopping(task) {
		stateColor = t.Warning
	} else if task.Active() {
		stateColor = t.Success
	}
	r := ui.Row(c.Key(task.Name)).FillWidth().MinHeight(33).Padding(4, 10)
	r.PopoverMenu(func(menu *ui.Menu) {
		m.menuTask = previous
		if previous == nil || previous.Name != task.Name {
			snapshot := task
			m.menuTask = &snapshot
		}
		if m.selected != row.Index {
			m.selected = row.Index
			m.selectionChanged()
			c.Invalidate()
		}
		m.taskMenu(menu, *m.menuTask)
	})
	if selected {
		if t.Radius > 0 && !c.Preferences().HighContrast {
			r.Background(t.SurfacePressed).Radius(t.Radius).Padding(4, 10, 4, 0)
		} else {
			nameColor, stateColor = t.AccentText, t.AccentText
		}
	}
	r.Children(func() {
		if selected && t.Radius > 0 && !c.Preferences().HighContrast {
			ui.Box(c).Width(3).Height(17).Radius(2).Background(t.Accent).Margin(0, 7, 0, 0)
		}
		ui.Text(c, task.Name).Grow(1).Basis(0).SingleLine().TextColor(nameColor).Tooltip(task.Name)
		ui.Text(c, m.stateText(task)).Width(58).TextAlign(ui.Center).TextColor(stateColor).FontSize(12)
	})
}

func (m *manager) isStopping(t scheduler.Task) bool {
	d := m.instances[t.Name]
	return t.Active() && (m.stopping.matches(t.Name) || d != nil && d.Phase == instance.Stopping)
}

func (m *manager) stateText(t scheduler.Task) string {
	msg := i18n.Text()
	switch {
	case m.isStopping(t):
		return msg.GUIStopping
	case t.State == "Queued":
		return msg.GUIQueued
	case t.Active():
		return msg.GUIRunning
	case t.State == "Ready":
		return msg.GUIStopped
	case t.State == "Disabled":
		return msg.GUIDisabled
	default:
		return msg.GUIUnknown
	}
}

func (m *manager) empty(c *ui.Context) {
	msg := i18n.Text()
	t := c.Theme()
	panel := ui.Column(c).Grow(1).Basis(0).Background(paper(c)).Border(1, t.Border).Radius(t.Radius)
	if m.showHistory {
		panel.Padding(12, 16).Children(func() {
			ui.Row(c).FillWidth().Shrink(0).Children(func() {
				ui.Text(c, msg.GUIEvents).FontWeight(600).FontSize(17)
				ui.Spacer(c)
				if ui.Button(c, msg.GUIBack).Clicked() {
					m.showHistory = false
				}
			})
			m.events.toolbar(c, "")
			ui.Divider(c)
			ui.Scroll(c).Grow(1).FillWidth().Children(func() { m.events.view(c) })
		})
		return
	}
	m.events.current, m.events.scope = nil, eventsCurrent
	title, detail := msg.GUINoTasks, msg.GUINoTasksHint
	switch {
	case m.loadErr != nil:
		title, detail = msg.GUIReadFailed, fmt.Sprintf(msg.GUIReadFailedHint, m.loadErr)
	case m.refreshing:
		title, detail = msg.GUILoadingTasks, ""
	case len(m.warnings) > 0:
		title, detail = msg.GUINoManagedTasks, msg.GUINoManagedTasksHint
	}
	panel.Padding(22).Center().Gap(10).Children(func() {
		ui.Text(c, title).FontWeight(600).FontSize(17)
		ui.Text(c, detail).TextColor(t.TextMuted).TextAlign(ui.Center)
		if ui.Button(c, msg.GUIViewEvents).Clicked() {
			m.showHistory = true
		}
	})
}

func (m *manager) restartPending(task scheduler.Task) bool {
	d := m.instances[task.Name]
	return task.Active() && d != nil && d.ConfigState == instance.ConfigPending
}

type taskAction struct {
	label, command string
	enabled        bool
}

func (m *manager) runActions(task scheduler.Task) []taskAction {
	msg := i18n.Text()
	canRun := !task.DemandStartDisabled && (task.State == "Ready" || task.State == "Running" || task.State == "Queued")
	active := task.Active() && !m.isStopping(task)
	restart := msg.GUIRestart
	if m.restartPending(task) {
		restart = msg.GUIRestartNow
	}
	return []taskAction{
		{msg.GUIStart, "start", canRun && !task.Active()},
		{msg.GUIStop, "stop", active && task.State != "Unknown"},
		{restart, "restart", canRun && active},
	}
}

func taskActions(task scheduler.Task) []taskAction {
	msg := i18n.Text()
	stopped := task.RequireStopped() == nil
	return []taskAction{
		{msg.GUIEdit, "edit", true},
		{msg.GUICopyMenu, "copy", true},
		{msg.GUIRenameMenu, "rename", stopped},
		{msg.GUIExport, "export", true},
		{msg.GUIDeleteMenu, "remove", stopped},
	}
}

func (m *manager) taskMenu(menu *ui.Menu, task scheduler.Task) {
	force := taskAction{i18n.Text().GUIForceStop, "force-stop", task.Active() && task.State != "Unknown"}
	if m.stopping.matches(task.Name) {
		force.command = "escalate-stop"
		force.enabled = force.enabled && !m.stopping.forcing
	}
	run := append(m.runActions(task), force)
	for _, group := range [][]taskAction{run, taskActions(task)} {
		for _, op := range group {
			if op.command == "edit" || op.command == "remove" {
				menu.Separator()
			}
			disabled := !op.enabled || m.busy != "" && op.command != "escalate-stop"
			if menu.Item(op.label).ID(op.command).Disabled(disabled).Chosen() {
				m.dispatch(op.command, task)
			}
		}
	}
}

func (m *manager) details(c *ui.Context, task scheduler.Task) {
	msg := i18n.Text()
	t := c.Theme()
	idle := m.busy == ""
	panel := ui.Column(c.Key(task.Name)).Grow(1).Basis(0)
	if t.Radius > 0 {
		panel.Background(paper(c)).Border(1, t.Border).Radius(7).Padding(13, 17, 0, 17)
	}
	panel.Children(func() {
		ui.Row(c).Gap(7).Margin(0, 0, 9, 0).Shrink(0).Children(func() {
			ui.Text(c, task.Name).FontSize(18).FontWeight(600).SingleLine().Tooltip(task.Name)
			state := ui.Text(c, m.stateText(task)).Shrink(0).TextColor(t.TextMuted)
			if m.isStopping(task) {
				state.TextColor(t.Warning)
			} else if task.Active() {
				state.TextColor(t.Success)
			}
			ui.Spacer(c)
			for _, op := range m.runActions(task) {
				if ui.Button(c, op.label).Shrink(0).MinWidth(58).Height(30).Disabled(!idle || !op.enabled).Clicked() {
					m.dispatch(op.command, task)
				}
			}
		})
		if task.Config.Description != "" {
			ui.Text(c, task.Config.Description).TextColor(t.TextMuted).MaxLines(2).Tooltip(task.Config.Description).Margin(0, 0, 10, 0)
		}
		tabs(c, &m.page, msg.GUIOverview, msg.GUILaunch, msg.GUIChecks, msg.GUIEvents)
		if m.page == detailEvents {
			m.events.toolbar(c, task.Name)
		} else {
			m.events.current, m.events.scope = nil, eventsCurrent
		}
		body := ui.Scroll(c.Key(m.page)).Grow(1).FillWidth().Padding(7, 12, 7, 1)
		if t.Radius == 0 {
			body.Background(paper(c)).Border(1, t.Border).Padding(9, 15)
		}
		body.Children(func() {
			switch m.page {
			case detailOverview:
				m.overview(c, task)
			case detailProcess:
				m.process(c, task)
			case detailCheck:
				m.checkPage(c, task)
			case detailEvents:
				m.events.view(c)
			}
		})
		ui.Row(c).Gap(7).Padding(11, 0).Shrink(0).Children(func() {
			for _, op := range taskActions(task) {
				button := ui.Button
				switch op.command {
				case "edit":
					button = ui.PrimaryButton
				case "remove":
					ui.Spacer(c)
				}
				b := button(c, op.label).Height(30).MinWidth(70).Padding(0, 9).Disabled(!idle || !op.enabled)
				if !op.enabled {
					b.Tooltip(msg.GUIStopFirst)
				}
				if b.Clicked() {
					m.dispatch(op.command, task)
				}
			}
		})
	})
}

// Align the label column with the longest translated headings, leaving room
// for values and inputs even when the system scales text up.
func labelWidth(c *ui.Context, minimum float32) float32 {
	msg := i18n.Text()
	width := minimum
	for _, label := range []string{msg.GUIStdout, msg.GUIDirectory, msg.GUILiveStopPolicy, msg.AppLabelLogRotateInterval, msg.AppLabelLogRotateKeep} {
		w, _ := c.MeasureText(0, ui.Span{Text: label, Size: c.Theme().FontSize})
		width = max(width, w+2)
	}
	return min(width, 128)
}

func property(c *ui.Context, label, value string) {
	ui.Row(c).FillWidth().Padding(6, 0).Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).Width(labelWidth(c, 82)).Shrink(0).TextColor(c.Theme().TextMuted)
		ui.Text(c, value).Grow(1).Basis(0).MinWidth(0).Selectable()
	})
}

func instanceOverview(c *ui.Context, d *instance.Details) {
	msg := i18n.Text()
	property(c, msg.GUIConfigStatus, d.ConfigText())
	if d == nil {
		property(c, msg.GUIInstance, msg.GUIUnknown)
		return
	}
	phase := d.PhaseText()
	if d.ProcessPID != nil {
		phase += fmt.Sprintf(" · PID %d", *d.ProcessPID)
	}
	property(c, msg.GUIPhase, phase)
	start := msg.GUIStarted
	if d.Phase == instance.Waiting {
		start = msg.GUILastStarted
	}
	property(c, start, fmt.Sprintf(msg.GUIStartTime, d.StartedAt.Local().Format(time.DateTime), d.UptimeText()))
	retries := fmt.Sprintf(msg.GUITotalRestarts, d.RestartCount)
	if consecutive := d.ConsecutiveText(); consecutive != "" {
		retries = fmt.Sprintf(msg.GUIConsecutiveRestarts, retries, consecutive)
	}
	property(c, msg.GUIAutoRestart, retries)
	if d.NextRestartAt != nil {
		next := d.NextRestartAt.Local().Format(time.DateTime)
		if d.RestartDelay != "" {
			next = fmt.Sprintf(msg.GUINextRestartTime, next, d.RestartDelay)
		}
		property(c, msg.GUINextRestart, next)
	}
	property(c, msg.GUILiveSupervisor, fmt.Sprintf("PID %d · %s", d.SupervisorPID, d.BuildText()))
	if d.VersionState == instance.VersionDifferent {
		property(c, msg.GUILocalVersion, fmt.Sprintf(msg.GUIDifferentVersion, instance.CurrentBuildText()))
	}
}

func (m *manager) overview(c *ui.Context, task scheduler.Task) {
	msg := i18n.Text()
	cfg := task.Config
	if task.DemandStartDisabled {
		ui.Text(c, msg.AppDemandStartDisabled).FillWidth().TextColor(c.Theme().Warning).Margin(0, 0, 7, 0)
	}
	showPathFirst := m.paths.actions[task.Command] != "" || m.supervisorPending(task)
	if showPathFirst {
		m.supervisorProperty(c, task)
		ui.Divider(c)
	}
	if task.Active() {
		details := m.instances[task.Name]
		if details != nil && m.stopping.matches(task.Name) {
			copy := *details
			copy.Phase, copy.NextRestartAt = instance.Stopping, nil
			details = &copy
		}
		instanceOverview(c, details)
		if details != nil && details.StopMethod != "" {
			live := config.Config{StopMethod: details.StopMethod, StopTimeout: details.StopTimeout}
			if live.StopMode() != cfg.StopMode() || live.StopMode() != "force" && live.StopDelay() != cfg.StopDelay() {
				property(c, msg.GUILiveStopPolicy, stopSummary(live))
			}
		}
		ui.Divider(c)
	}
	property(c, msg.GUIExecutable, cfg.Executable)
	property(c, msg.GUIDirectory, cfg.Directory())
	property(c, msg.GUIAutostart, cfg.AutostartText())
	property(c, msg.GUIRestartPolicy, restartSummary(cfg))
	property(c, msg.GUIStopPolicy, stopSummary(cfg))
	ui.Divider(c)
	property(c, msg.GUILastRun, cmp.Or(task.LastRun, msg.GUIUnknown))
	property(c, msg.GUILastResult, resultcode.Text(task.LastResult, msg.GUIUnknown))
	if !showPathFirst {
		property(c, msg.GUISupervisor, task.Command)
	}
}

func previewHeader(c *ui.Context, label, summary, show, hide string, visible *bool) {
	ui.Row(c).FillWidth().Gap(8).Padding(6, 0).Children(func() {
		ui.Text(c, label).Width(labelWidth(c, 82)).Shrink(0).TextColor(c.Theme().TextMuted)
		ui.Text(c, summary)
		action := show
		if *visible {
			action = hide
		}
		if ui.Button(c, action).Clicked() {
			*visible = !*visible
		}
	})
}

func (m *manager) process(c *ui.Context, task scheduler.Task) {
	msg := i18n.Text()
	cfg := task.Config
	if len(cfg.Arguments) == 0 {
		property(c, msg.GUIArguments, argumentCount(0))
	} else {
		previewHeader(c, msg.GUIArguments, argumentCount(len(cfg.Arguments)), msg.GUIShow, msg.GUIHide, &m.showArgs)
		if m.showArgs {
			ui.Text(c, formatArguments(cfg.Arguments)).Selectable().FillWidth().Padding(5, 0, 10, 0)
		}
	}
	m.environment(c, cfg.Environment)
	ui.Divider(c)
	property(c, msg.GUIStdin, cmp.Or(cfg.Stdin, "NUL"))
	m.outputRow(c, task, "stdout", msg.GUIStdout, cfg.Stdout)
	m.outputRow(c, task, "stderr", msg.GUIStderr, cfg.Stderr)
	m.logSettings(c, task)
	property(c, msg.GUIScheduledTask, `\Backrun\`+task.Name)
}

func (m *manager) environment(c *ui.Context, rules []config.EnvVar) {
	msg := i18n.Text()
	if len(rules) == 0 {
		property(c, msg.GUIEnvironment, msg.GUIInherit)
		return
	}
	summary := msg.GUIOneRule
	if len(rules) > 1 {
		summary = fmt.Sprintf(msg.GUIRuleCount, len(rules))
	}
	if slices.ContainsFunc(rules, func(v config.EnvVar) bool { return !v.Unset }) {
		previewHeader(c, msg.GUIEnvironment, summary, msg.GUIShowValues, msg.GUIHideValues, &m.showEnv)
	} else {
		property(c, msg.GUIEnvironment, summary)
	}
	for _, v := range rules {
		assignment := v.Name
		if m.showEnv && !v.Unset {
			assignment += "=" + v.Value
		}
		property(c, envLabel(v), assignment)
	}
}

func (m *manager) checkPage(c *ui.Context, t scheduler.Task) {
	msg := i18n.Text()
	theme := c.Theme()
	ui.Row(c).Gap(9).Padding(5, 0).Children(func() {
		if ui.Button(c, msg.GUIRunChecks).Disabled(m.busy != "").Clicked() {
			m.dispatch("check", t)
		}
		ui.Text(c, msg.GUIRunChecksHint).TextColor(theme.TextMuted)
	})
	levelWidth, _ := c.MeasureText(0, ui.Span{Text: msg.AppLevelWarning, Size: theme.FontSize})
	for _, r := range m.checks {
		ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Start).Padding(7, 0).Children(func() {
			ui.Text(c, r.Label()).Width(labelWidth(c, 72)).TextColor(theme.TextMuted)
			ui.Text(c, r.LevelText()).TextColor(checkColor(c, r.Level)).Width(max(40, levelWidth+2))
			action := m.paths.actions[t.Command]
			offer := r.Key == "supervisor" && r.Path == t.Command &&
				(action == "repair" && r.Level == "error" || action == "rebind" && r.Level == "warning")
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				ui.Text(c, r.Message).Selectable()
				if r.Path != "" && r.Path != "NUL" {
					ui.Text(c, r.Path).TextColor(theme.TextMuted).FontSize(12).Selectable()
				}
				if offer {
					ui.Text(c, msg.GUIRepairTarget+" · "+m.paths.exe).FontSize(12).Selectable()
				} else if r.Key == "version" && m.supervisorPending(t) {
					ui.Text(c, msg.GUIRepairNext).TextColor(theme.TextMuted).FontSize(12)
				}
			})
			if offer {
				m.pathButton(c, t, action)
			}
		})
	}
}

func (m *manager) statusBar(c *ui.Context) {
	msg := i18n.Text()
	t := c.Theme()
	ui.Row(c).Shrink(0).Gap(14).Padding(6, 15).MinHeight(32).Children(func() {
		count := 0
		for _, task := range m.tasks {
			if task.Active() {
				count++
			}
		}
		if m.loadErr == nil {
			ui.Text(c, fmt.Sprintf(msg.GUIStatusSummary, len(m.tasks), count)).FontSize(12).TextColor(t.TextMuted)
			if len(m.warnings) > 0 && ui.Button(c, fmt.Sprintf(msg.GUISkipped, len(m.warnings))).Clicked() {
				m.dispatch("warnings", scheduler.Task{})
			}
			if m.busy == "" && m.restartPending(m.current()) {
				ui.Text(c, msg.GUIPending).FontSize(12).TextColor(t.Warning).Shrink(0)
			}
		}
		text := cmp.Or(m.busy, m.message, msg.GUIReady)
		if m.loadErr != nil {
			text = msg.GUILoadFailed
		}
		ui.Text(c, text).Grow(1).Basis(0).SingleLine().TextAlign(ui.End).TextColor(t.TextMuted).FontSize(12).Tooltip(text)
	})
}
