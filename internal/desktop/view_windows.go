package desktop

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/instance"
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
	if !m.nextRefresh.IsZero() && !m.refreshing && !m.editing && m.busy == "" && c.WindowActive() && !c.WindowHidden() {
		if wait := m.nextRefresh.Sub(c.Now()); wait > 0 {
			c.After(wait)
		} else {
			m.refresh("")
		}
	}
	if m.busy == "" && !m.editing {
		switch {
		case c.Shortcut(0, ui.KeyF5):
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
}

func (m *manager) sidebar(c *ui.Context) {
	t := c.Theme()
	width, _ := c.Size()
	width = min(320, max(225, width*0.265))
	ui.Column(c).Width(width).Shrink(0).Gap(9).Children(func() {
		// Keep both pairs on one line at 225 DIP. With larger system text,
		// wrap the second pair together instead of widening the list.
		pad := min(9, 5+(width-225)/8)
		button := func(label, action, tip string) {
			newButton := ui.Button
			if action == "add" {
				newButton = ui.PrimaryButton
			}
			disabled := m.busy != "" || (m.loadErr != nil && (action == "add" || action == "import"))
			if newButton(c, label).MinHeight(30).PaddingX(pad).Tooltip(tip).Disabled(disabled).Clicked() {
				m.dispatch(action, scheduler.Task{})
			}
		}
		ui.Row(c).Gap(4).Wrap().Shrink(0).Children(func() {
			ui.Row(c).Gap(4).Shrink(0).Children(func() {
				button("新建", "add", "新建任务 (Ctrl+N)")
				button("导入…", "import", "从 Backrun XML 新建任务")
			})
			ui.Spacer(c)
			ui.Row(c).Gap(4).Shrink(0).Children(func() {
				button("检查全部…", "check-all", "检查所有任务的运行条件和配置状态")
				button("刷新", "refresh", "F5")
			})
		})
		rail := ui.Column(c).Grow(1).FillWidth()
		if t.Radius == 0 {
			rail.Border(1, t.Border).Background(paper(c))
		}
		rail.Children(func() {
			ui.Row(c).Height(31).Padding(0, 10).Shrink(0).Children(func() {
				ui.Text(c, "任务名称").TextColor(t.TextMuted).Grow(1)
				ui.Text(c, "状态").Width(58).TextAlign(ui.Center).TextColor(t.TextMuted)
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
			list := ui.List(c, &m.list, len(m.tasks)).Grow(1).FillWidth().Label("任务列表")
			list.Rows(func(row ui.ListRow) {
				m.taskRow(row, m.tasks[row.Index])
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
	})
}

func (m *manager) selectionChanged() {
	m.checks, m.showArgs, m.showEnv = nil, false, false
	m.events.scope = eventsCurrent
}

func (m *manager) taskRow(row ui.ListRow, task scheduler.Task) {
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
		if m.selected != row.Index {
			m.selected = row.Index
			m.selectionChanged()
			c.Invalidate()
		}
		m.taskMenu(menu, task)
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
	switch {
	case m.isStopping(t):
		return "正在停止"
	case t.State == "Queued":
		return "排队中"
	case t.Active():
		return "运行中"
	case t.State == "Ready":
		return "已停止"
	case t.State == "Disabled":
		return "已禁用"
	default:
		return "未知"
	}
}

func (m *manager) empty(c *ui.Context) {
	t := c.Theme()
	panel := ui.Column(c).Grow(1).Basis(0).Background(paper(c)).Border(1, t.Border).Radius(t.Radius)
	if m.showHistory {
		panel.Padding(12, 16).Children(func() {
			ui.Row(c).FillWidth().Shrink(0).Children(func() {
				ui.Text(c, "事件记录").FontWeight(600).FontSize(17)
				ui.Spacer(c)
				if ui.Button(c, "返回").Clicked() {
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
	title, detail := "还没有任务", "点击左侧的“新建”或从 XML 导入。"
	switch {
	case m.loadErr != nil:
		title, detail = "无法读取任务", m.loadErr.Error()+"。请检查任务计划程序后刷新。"
	case m.refreshing:
		title, detail = "正在读取任务…", ""
	case len(m.warnings) > 0:
		title, detail = "没有可管理的任务", "部分任务未能读取，点击下方的提示查看原因。"
	}
	panel.Padding(22).Center().Gap(10).Children(func() {
		ui.Text(c, title).FontWeight(600).FontSize(17)
		ui.Text(c, detail).TextColor(t.TextMuted).TextAlign(ui.Center)
		if ui.Button(c, "查看事件记录").Clicked() {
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
	canRun := task.State == "Ready" || task.State == "Running" || task.State == "Queued"
	active := task.Active() && !m.isStopping(task)
	restart := "重启"
	if m.restartPending(task) {
		restart = "立即重启"
	}
	return []taskAction{
		{"启动", "start", canRun && !task.Active()},
		{"停止", "stop", active && task.State != "Unknown"},
		{restart, "restart", canRun && active},
	}
}

func taskActions(task scheduler.Task) []taskAction {
	stopped := task.RequireStopped() == nil
	return []taskAction{
		{"编辑…", "edit", true},
		{"复制…", "copy", true},
		{"重命名…", "rename", stopped},
		{"导出…", "export", true},
		{"删除…", "remove", stopped},
	}
}

func (m *manager) taskMenu(menu *ui.Menu, task scheduler.Task) {
	force := taskAction{"强制停止", "force-stop", task.Active() && task.State != "Unknown"}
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
		tabs(c, &m.page, "概览", "启动配置", "运行检查", "事件记录")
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
					b.Tooltip("请先停止任务")
				}
				if b.Clicked() {
					m.dispatch(op.command, task)
				}
			}
		})
	})
}

func property(c *ui.Context, label, value string) {
	ui.Row(c).FillWidth().Padding(6, 0).Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).Width(82).Shrink(0).TextColor(c.Theme().TextMuted)
		ui.Text(c, value).Grow(1).Basis(0).MinWidth(0).Selectable()
	})
}

func instanceOverview(c *ui.Context, d *instance.Details) {
	property(c, "配置状态", d.ConfigText())
	if d == nil {
		property(c, "运行实例", "未知")
		return
	}
	phase := d.PhaseText()
	if d.ProcessPID != nil {
		phase += fmt.Sprintf(" · PID %d", *d.ProcessPID)
	}
	property(c, "运行阶段", phase)
	start := "本轮启动"
	if d.Phase == instance.Waiting {
		start = "上轮启动"
	}
	property(c, start, d.StartedAt.Local().Format(time.DateTime)+" · 运行 "+d.UptimeText())
	retries := fmt.Sprintf("累计 %d 次", d.RestartCount)
	if consecutive := d.ConsecutiveText(); consecutive != "" {
		retries += " · 连续 " + consecutive
	}
	property(c, "自动重启", retries)
	if d.NextRestartAt != nil {
		next := d.NextRestartAt.Local().Format(time.DateTime)
		if d.RestartDelay != "" {
			next += " · 本次延迟 " + d.RestartDelay
		}
		property(c, "下次重启", next)
	}
	property(c, "当前监管器", fmt.Sprintf("PID %d · %s", d.SupervisorPID, d.BuildText()))
	if d.VersionState == instance.VersionDifferent {
		property(c, "本地版本", instance.CurrentBuildText()+" · 与监管器版本不同")
	}
}

func (m *manager) overview(c *ui.Context, task scheduler.Task) {
	cfg := task.Config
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
			if stopSummary(live) != stopSummary(cfg) {
				property(c, "当前停止策略", stopSummary(live))
			}
		}
		ui.Divider(c)
	}
	property(c, "目标程序", cfg.Executable)
	property(c, "工作目录", cfg.Directory())
	property(c, "登录自启", cfg.AutostartText())
	property(c, "重启策略", restartSummary(cfg))
	property(c, "停止策略", stopSummary(cfg))
	ui.Divider(c)
	property(c, "上次运行", cmp.Or(task.LastRun, "未知"))
	result := "未知"
	if task.LastResult != nil {
		result = fmt.Sprintf("%d (0x%08X)", *task.LastResult, *task.LastResult)
	}
	property(c, "上次结果", result)
	property(c, "监管程序", task.Command)
}

func previewHeader(c *ui.Context, label, summary, suffix string, visible *bool) {
	ui.Row(c).FillWidth().Gap(8).Padding(6, 0).Children(func() {
		ui.Text(c, label).Width(82).TextColor(c.Theme().TextMuted)
		ui.Text(c, summary)
		action := "显示"
		if *visible {
			action = "隐藏"
		}
		if ui.Button(c, action+suffix).Clicked() {
			*visible = !*visible
		}
	})
}

func (m *manager) process(c *ui.Context, task scheduler.Task) {
	cfg := task.Config
	if len(cfg.Arguments) == 0 {
		property(c, "启动参数", "0 个参数")
	} else {
		previewHeader(c, "启动参数", fmt.Sprintf("%d 个参数", len(cfg.Arguments)), "", &m.showArgs)
		if m.showArgs {
			ui.Text(c, formatArguments(cfg.Arguments)).Selectable().FillWidth().Padding(5, 0, 10, 0)
		}
	}
	m.environment(c, cfg.Environment)
	ui.Divider(c)
	property(c, "标准输入", cmp.Or(cfg.Stdin, "NUL"))
	m.outputRow(c, task, "stdout", "标准输出", cfg.Stdout)
	m.outputRow(c, task, "stderr", "标准错误", cfg.Stderr)
	property(c, "计划任务", `\Backrun\`+task.Name)
}

func (m *manager) environment(c *ui.Context, rules []config.EnvVar) {
	if len(rules) == 0 {
		property(c, "环境变量", "继承")
		return
	}
	summary := fmt.Sprintf("%d 条规则", len(rules))
	if slices.ContainsFunc(rules, func(v config.EnvVar) bool { return !v.Unset }) {
		previewHeader(c, "环境变量", summary, "值", &m.showEnv)
	} else {
		property(c, "环境变量", summary)
	}
	for _, v := range rules {
		assignment := v.Name
		if m.showEnv && !v.Unset {
			assignment += "=" + v.Value
		}
		property(c, envAction(v), assignment)
	}
}

func (m *manager) checkPage(c *ui.Context, t scheduler.Task) {
	theme := c.Theme()
	ui.Row(c).Gap(9).Padding(5, 0).Children(func() {
		if ui.Button(c, "检查运行条件").Disabled(m.busy != "").Clicked() {
			m.dispatch("check", t)
		}
		ui.Text(c, "只读检查，不启动程序").TextColor(theme.TextMuted)
	})
	for _, r := range m.checks {
		ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Start).Padding(7, 0).Children(func() {
			ui.Text(c, r.Label()).Width(72).TextColor(theme.TextMuted)
			ui.Text(c, r.LevelText()).TextColor(checkColor(c, r.Level)).Width(40)
			ui.Column(c).Grow(1).Basis(0).Children(func() {
				ui.Text(c, r.Message).Selectable()
				if r.Path != "" && r.Path != "NUL" {
					ui.Text(c, r.Path).TextColor(theme.TextMuted).FontSize(12).Selectable()
				}
			})
		})
	}
}

func (m *manager) statusBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Shrink(0).Gap(14).Padding(6, 15).MinHeight(32).Children(func() {
		count := 0
		for _, task := range m.tasks {
			if task.Active() {
				count++
			}
		}
		if m.loadErr == nil {
			ui.Text(c, fmt.Sprintf("%d 个任务    %d 个运行中", len(m.tasks), count)).FontSize(12).TextColor(t.TextMuted)
			if len(m.warnings) > 0 && ui.Button(c, fmt.Sprintf("已跳过 %d 项", len(m.warnings))).Clicked() {
				m.dispatch("warnings", scheduler.Task{})
			}
			if m.busy == "" && m.restartPending(m.current()) {
				ui.Text(c, "配置已保存，重启任务后生效").FontSize(12).TextColor(t.Warning).Shrink(0)
			}
		}
		text := cmp.Or(m.busy, m.message, "就绪")
		if m.loadErr != nil {
			text = "读取失败"
		}
		ui.Text(c, text).Grow(1).Basis(0).SingleLine().TextAlign(ui.End).TextColor(t.TextMuted).FontSize(12).Tooltip(text)
	})
}
