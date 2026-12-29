// Package desktop implements Backrun's no-argument Windows task manager.
package desktop

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/taskfile"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func Show() error {
	mygo.App.SetMenu(nil)
	mygo.App.WhenReady(func() {
		m := newManager()
		m.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "Backrun", Width: 920, Height: 580, MinWidth: 720, MinHeight: 420,
			Content: ui.View(m.view),
		})
		m.window.OnClose(func(e *mygo.CloseEvent) {
			if m.editing || m.writing {
				e.PreventDefault()
			}
		})
		m.refresh("")
	})
	return mygo.App.Run()
}

// All fields belong to the UI thread. Workers receive immutable snapshots,
// never a scheduler connection or a pointer into an editable form.
type manager struct {
	window                   *mygo.Window
	tasks                    []scheduler.Task
	instances                map[string]*instance.Details
	list                     ui.ListState
	selected, page           int
	reveal, editing, writing bool
	showArgs, showEnv        bool
	showHistory              bool
	checks                   []core.CheckResult
	checkRuntime             bool
	events                   eventPanel
	outputs                  outputActions
	warnings                 []error
	busy, message            string
	stopping                 *pendingStop
	loadErr                  error
	refreshing               bool
	refreshID                uint64
	nextRefresh              time.Time
	dispatch                 func(string, scheduler.Task)
}

type pendingStop struct {
	name    string
	forcing bool
}

func (s *pendingStop) matches(name string) bool { return s != nil && s.name == name }

func newManager() *manager {
	m := &manager{selected: -1}
	m.events.read = m.readEvents
	m.outputs = outputActions{lookup: m.lookupOutputApps, open: m.openOutput}
	m.list.Selected = &m.selected
	m.list.Label = func(i int) string { return m.tasks[i].Name }
	// Dispatch outside the frame. Native dialogs can run a nested event loop.
	m.dispatch = func(action string, t scheduler.Task) {
		pending := m.stopping
		m.window.Update(func() {
			if m.window.IsDestroyed() || m.editing {
				return
			}
			if action == "escalate-stop" {
				m.escalateStop(pending, t.Name)
			} else if m.busy == "" {
				m.perform(action, t)
			}
		})
	}
	return m
}

// Only signal an already stopping supervisor. A scheduler fallback could kill
// the new instance after restart. The original worker owns completion and UI.
func (m *manager) escalateStop(pending *pendingStop, name string) {
	if pending != m.stopping || !pending.matches(name) || pending.forcing {
		return
	}
	pending.forcing = true
	go func() {
		if !instance.RequestStop(name, true, nil) {
			m.window.Update(func() { pending.forcing = false })
		}
	}()
}

func (m *manager) current() scheduler.Task {
	if m.selected >= 0 && m.selected < len(m.tasks) {
		return m.tasks[m.selected]
	}
	return scheduler.Task{}
}

func (m *manager) setTasks(tasks []scheduler.Task, prefer string) {
	old := m.current()
	name := cmp.Or(prefer, old.Name)
	m.tasks = tasks
	index := slices.IndexFunc(tasks, func(t scheduler.Task) bool { return strings.EqualFold(t.Name, name) })
	if index < 0 {
		index = min(max(0, m.selected), len(tasks)-1)
	}
	m.selected = index
	current := m.current()
	if current.State != old.State {
		m.checks = nil
	}
	if !current.SameDefinition(old) || prefer != "" {
		m.checks, m.showArgs, m.showEnv = nil, false, false
	} else if m.checkRuntime && m.checks != nil && current.Active() {
		row := core.TaskCheck{Checks: m.checks}
		m.checks = row.WithRuntime(m.instances[current.Name]).Checks
	}
	if current.Name != old.Name || prefer != "" {
		m.reveal = true
		m.page = 0
	}
}

// Every COM session is opened, used and closed on one worker goroutine.
func loadTasks() ([]scheduler.Task, []error, error) {
	s, err := core.Open("list", "")
	if err != nil {
		return nil, nil, err
	}
	defer s.Close()
	return s.List()
}

func (m *manager) refresh(prefer string) {
	m.refreshThen(prefer, nil)
}

func (m *manager) refreshThen(prefer string, onSuccess func()) {
	// A save or control operation may finish during an earlier enumeration.
	// Only the latest request can publish its snapshot and selection.
	m.refreshID++
	id := m.refreshID
	m.refreshing = true
	go func() {
		tasks, warnings, err := loadTasks()
		// Publish the live details with the same list snapshot. A selection
		// change then needs no I/O and cannot show the previous task's PID.
		instances := make(map[string]*instance.Details)
		for _, task := range tasks {
			if task.Active() {
				instances[task.Name] = core.Runtime(task)
			}
		}
		m.window.Update(func() {
			if id != m.refreshID || m.window.IsDestroyed() {
				return
			}
			m.refreshing = false
			m.nextRefresh = time.Now().Add(5 * time.Second)
			// The active window polls every five seconds. Log a continuous
			// scheduler outage once, until a successful refresh clears it.
			if err != nil && m.loadErr == nil {
				reportGUIError("读取任务列表", err)
			}
			m.loadErr = err
			m.instances = instances
			if err == nil {
				m.warnings = warnings
				m.setTasks(tasks, prefer)
				if onSuccess != nil {
					onSuccess()
				}
			}
		})
	}()
}

func (m *manager) perform(action string, t scheduler.Task) {
	switch action {
	case "refresh":
		m.message, m.checks = "", nil
		m.events.current = nil
		m.outputs.cache = nil
		if !m.refreshing {
			m.refresh("")
		}
	case "warnings":
		if err := errors.Join(m.warnings...); err != nil {
			_, dialogErr := mygo.Dialog.Message(mygo.MessageOptions{Parent: m.window, Type: mygo.MessageWarning,
				Title: "Backrun", Message: "以下任务未能读取，已跳过", Detail: err.Error()})
			if dialogErr != nil {
				reportGUIError("显示任务警告", dialogErr)
			}
		}
	case "add":
		m.openEditor(action, "新建任务", scheduler.Task{}, newTaskEditor("", config.Config{}))
	case "edit":
		m.openEditor(action, "编辑任务 · "+t.Name, t, newTaskEditor(t.Name, t.Config))
	case "copy":
		m.openEditor(action, "复制任务 · "+t.Name, t, newTaskEditor("", core.CopyConfig(t)))
	case "rename":
		if t.RequireStopped() == nil {
			m.openEditor(action, "重命名任务", t, nil)
		}
	case "import":
		m.importXML()
	case "export":
		m.exportXML(t)
	case "check-all":
		m.openChecks()
	case "check":
		m.busy = "正在检查运行条件…"
		go func() {
			report, err := core.Check(t, false)
			m.window.Update(func() {
				m.busy = ""
				if m.window.IsDestroyed() {
					return
				}
				if err != nil {
					showError(m.window, "检查运行条件", err)
					return
				}
				if current := m.current(); current.SameDefinition(t) && current.State == t.State {
					m.checks, m.checkRuntime = report, false
				}
			})
		}()
	case "remove":
		if confirm(m.window, "删除任务“"+t.Name+"”？", "只删除任务定义。程序、工作目录和日志文件会保留。", "删除") {
			m.change(action, t)
		}
	case "start", "stop", "restart", "force-stop":
		m.change(action, t)
	}
}

func (m *manager) change(action string, t scheduler.Task) {
	m.busy = "正在处理“" + t.Name + "”…"
	if t.Active() && (action == "stop" || action == "force-stop" || action == "restart") {
		// Polling pauses during writes. Keep the pending state local to
		// this task until the worker finishes and refreshes the snapshot.
		m.stopping = &pendingStop{name: t.Name, forcing: action == "force-stop"}
		m.busy = "正在停止“" + t.Name + "”…"
	}
	m.writing = true
	go func() {
		s, err := core.Open(action, t.Name)
		if err == nil {
			switch action {
			case "remove":
				err = s.RemoveUnchanged(t)
			case "force-stop":
				_, err = s.ControlForceUnchanged(t, "stop")
			default:
				_, err = s.ControlUnchanged(t, action)
			}
			s.Close()
		}
		m.window.Update(func() {
			m.writing = false
			m.busy, m.stopping = "", nil
			if m.window.IsDestroyed() {
				return
			}
			m.message = ""
			if err != nil {
				showError(m.window, "执行 "+action, err)
			} else {
				m.message = t.Name + " · " + map[string]string{"remove": "已删除", "start": "已请求启动", "stop": "已停止", "force-stop": "已强制停止", "restart": "已请求重启"}[action]
				delete(m.instances, t.Name)
			}
			m.checks = nil
			m.events.current = nil
			m.refresh("")
		})
	}()
}

// Only fixed operation labels go into the shared Windows log. The original
// message, including any user-provided paths, stays in the dialog.
func reportGUIError(operation string, err error) {
	_ = eventlog.Write(eventlog.GUIFailed, eventlog.FailureText("GUI "+operation, err))
}

func showError(w *mygo.Window, operation string, err error) {
	reportGUIError(operation, err)
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: w, Title: "Backrun", Type: mygo.MessageError, Message: err.Error(), Buttons: []string{"确定"}})
}

func confirm(w *mygo.Window, message, detail, action string) bool {
	r, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: w, Title: "Backrun", Type: mygo.MessageWarning, Message: message, Detail: detail,
		Buttons: []string{action, "取消"}, DefaultButton: 1, CancelButton: 1,
	})
	if err != nil {
		reportGUIError("显示确认框", err)
		return false
	}
	return r.Button == 0
}

var xmlFilter = []mygo.FileFilter{{Name: "Backrun XML", Extensions: []string{"xml"}}}

func (m *manager) importXML() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: m.window, Title: "导入 Backrun 任务", Filters: xmlFilter})
	if err != nil {
		showError(m.window, "选择导入文件", err)
		return
	}
	if len(paths) == 0 {
		return
	}
	m.busy = "正在读取 XML…"
	go func() {
		name, cfg, err := taskfile.Read(paths[0], nil)
		m.window.Update(func() {
			m.busy = ""
			if m.window.IsDestroyed() {
				return
			}
			if err != nil {
				showError(m.window, "读取导入文件", err)
				return
			}
			m.openEditor("add", "导入任务 · 请核对配置", scheduler.Task{}, newImportEditor(name, cfg))
		})
	}()
}

func (m *manager) exportXML(t scheduler.Task) {
	if !confirm(m.window, "导出“"+t.Name+"”的配置？", "XML 包含完整启动参数和环境变量明文，请妥善保管。", "继续") {
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: m.window, Title: "导出 Backrun 任务", DefaultPath: t.Name + ".xml", Filters: xmlFilter})
	if err != nil {
		showError(m.window, "选择导出文件", err)
		return
	}
	if path == "" {
		return
	}
	m.busy = "正在导出 XML…"
	m.writing = true
	go func() {
		data, err := config.EncodeExport(t.Name, t.Config)
		if err == nil {
			err = taskfile.Write(path, data, true)
		}
		m.window.Update(func() {
			m.busy, m.writing = "", false
			if m.window.IsDestroyed() {
				return
			}
			if err != nil {
				showError(m.window, "导出任务", err)
				return
			}
			m.message = fmt.Sprintf("已导出到 %s", path)
		})
	}()
}
