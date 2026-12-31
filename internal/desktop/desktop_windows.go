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
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/taskfile"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func Show() error {
	mygo.App.SetMenu(nil)
	defer mygo.App.OnWindowCreated(setCaptionIcon)()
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
	paths                    supervisorPaths
	instances                map[string]*instance.Details
	list                     ui.ListState
	selected, page           int
	reveal, editing, writing bool
	showArgs, showEnv        bool
	showHistory              bool
	checks                   []core.CheckResult
	events                   eventPanel
	outputs                  outputActions
	warnings                 []error
	busy, message            string
	stopping                 *pendingStop
	loadErr                  error
	menuTask                 *scheduler.Task
	queuedActions            int
	refreshing               bool
	refreshID                uint64
	nextRefresh              time.Time
	pendingRefresh           *taskRefresh
	readTasks                func(func(taskRefresh))
	dispatch                 func(string, scheduler.Task)
}

type taskRefresh struct {
	tasks     []scheduler.Task
	paths     supervisorPaths
	instances map[string]*instance.Details
	warnings  []error
	err       error
	prefer    string
	onSuccess func()
}

type pendingStop struct {
	name    string
	forcing bool
}

func (s *pendingStop) matches(name string) bool { return s != nil && s.name == name }

func newManager() *manager {
	m := &manager{selected: -1}
	m.readTasks = m.readTaskSnapshot
	m.events.read = m.readEvents
	m.outputs = outputActions{lookup: m.lookupOutputApps, open: m.openOutput}
	m.list.Selected = &m.selected
	m.list.Label = func(i int) string { return m.tasks[i].Name }
	// Dispatch outside the frame. Native dialogs can run a nested event loop.
	m.dispatch = func(action string, t scheduler.Task) {
		pending := m.stopping
		// The menu may close and the view rebuild before Update runs.
		// Give the chosen operation a chance to supersede a held refresh.
		m.queuedActions++
		m.window.Update(func() {
			defer func() { m.queuedActions-- }()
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
	} else if m.checks != nil && current.Active() {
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
	m.pendingRefresh = nil
	m.readTasks(func(r taskRefresh) {
		if id != m.refreshID {
			return
		}
		r.prefer, r.onSuccess = prefer, onSuccess
		m.pendingRefresh = &r
		m.applyRefresh()
	})
}

func (m *manager) readTaskSnapshot(done func(taskRefresh)) {
	go func() {
		tasks, warnings, err := loadTasks()
		paths := inspectSupervisors(tasks)
		// Publish the live details with the same list snapshot. A selection
		// change then needs no I/O and cannot show the previous task's PID.
		instances := make(map[string]*instance.Details)
		for _, task := range tasks {
			if task.Active() {
				instances[task.Name] = core.Runtime(task)
			}
		}
		m.window.Update(func() {
			if !m.window.IsDestroyed() {
				done(taskRefresh{tasks: tasks, paths: paths, instances: instances, warnings: warnings, err: err})
			}
		})
	}()
}

func (m *manager) canRefresh() bool {
	return m.menuTask == nil && m.queuedActions == 0 && m.busy == "" && !m.editing
}

func (m *manager) applyRefresh() {
	r := m.pendingRefresh
	if r == nil || !m.canRefresh() {
		return
	}
	m.pendingRefresh = nil
	m.refreshing = false
	m.nextRefresh = time.Now().Add(5 * time.Second)
	// The active window polls every five seconds. Log a continuous
	// scheduler outage once, until a successful refresh clears it.
	if r.err != nil && m.loadErr == nil {
		reportGUIError("read-tasks", r.err)
	}
	m.loadErr = r.err
	m.instances = r.instances
	if r.err == nil {
		m.warnings = r.warnings
		m.paths = r.paths
		m.setTasks(r.tasks, r.prefer)
		if r.onSuccess != nil {
			r.onSuccess()
		}
	}
}

func (m *manager) perform(action string, t scheduler.Task) {
	msg := i18n.Text()
	switch action {
	case "refresh":
		if m.menuTask != nil {
			return
		}
		m.message, m.checks = "", nil
		m.events.current = nil
		m.outputs.cache = nil
		if !m.refreshing {
			m.refresh("")
		}
	case "warnings":
		if err := errors.Join(m.warnings...); err != nil {
			_, dialogErr := mygo.Dialog.Message(mygo.MessageOptions{Parent: m.window, Type: mygo.MessageWarning,
				Title: "Backrun", Message: msg.GUISkippedWarning, Detail: err.Error()})
			if dialogErr != nil {
				reportGUIError("show-warnings", dialogErr)
			}
		}
	case "add":
		m.openEditor(action, msg.GUINewTitle, scheduler.Task{}, newTaskEditor("", config.Config{}))
	case "edit":
		m.openEditor(action, fmt.Sprintf(msg.GUIEditTitle, t.Name), t, newTaskEditor(t.Name, t.Config))
	case "copy":
		m.openEditor(action, fmt.Sprintf(msg.GUICopyTitle, t.Name), t, newTaskEditor("", core.CopyConfig(t)))
	case "rename":
		if t.RequireStopped() == nil {
			m.openEditor(action, msg.GUIRenameTitle, t, nil)
		}
	case "import":
		m.importXML()
	case "export":
		m.exportXML(t)
	case "check-all":
		m.openChecks()
	case "check":
		m.busy = msg.GUIChecking
		go func() {
			report, err := core.Check(t, false)
			paths := inspectSupervisors([]scheduler.Task{t})
			m.window.Update(func() {
				m.busy = ""
				if m.window.IsDestroyed() {
					return
				}
				if err != nil {
					showError(m.window, "check", err)
					return
				}
				if current := m.current(); current.SameDefinition(t) && current.State == t.State {
					if m.paths.actions == nil {
						m.paths = paths
					} else if op, ok := paths.actions[t.Command]; ok {
						m.paths.actions[t.Command] = op
					} else {
						delete(m.paths.actions, t.Command)
					}
					if t.Active() {
						report = (core.TaskCheck{Checks: report}).WithRuntime(m.instances[t.Name]).Checks
					}
					m.checks = report
				}
			})
		}()
	case "remove":
		if confirm(m.window, fmt.Sprintf(msg.GUIConfirmDelete, t.Name), msg.GUIDeleteHint, msg.GUIDelete) {
			m.change(action, t)
		}
	case "start", "stop", "restart", "force-stop", "repair", "rebind":
		m.change(action, t)
	}
}

func (m *manager) change(action string, t scheduler.Task) {
	m.busy = fmt.Sprintf(i18n.Text().GUIProcessing, t.Name)
	if t.Active() && (action == "stop" || action == "force-stop" || action == "restart") {
		// Polling pauses during writes. Keep the pending state local to
		// this task until the worker finishes and refreshes the snapshot.
		m.stopping = &pendingStop{name: t.Name, forcing: action == "force-stop"}
		m.busy = fmt.Sprintf(i18n.Text().GUIStoppingTask, t.Name)
	}
	m.writing = true
	go func() {
		s, err := core.Open(action, t.Name)
		if err == nil {
			switch action {
			case "remove":
				err = s.RemoveUnchanged(t)
			case "repair", "rebind":
				err = s.RepairTask(t, action)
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
				showError(m.window, action, err)
			} else {
				msg := i18n.Text()
				m.message = t.Name + " · " + map[string]string{
					"remove": msg.GUIDeleted, "start": msg.GUIStartRequested, "stop": msg.GUIStopped,
					"force-stop": msg.GUIForced, "restart": msg.GUIRestartRequested,
					"repair": msg.GUIRepairDone, "rebind": msg.GUIRebindDone,
				}[action]
				if action != "repair" && action != "rebind" {
					delete(m.instances, t.Name)
				}
			}
			m.checks = nil
			m.events.current = nil
			if action == "repair" || action == "rebind" {
				m.refreshThen("", func() {
					if current := m.current(); m.page == detailCheck && current.Name == t.Name {
						m.dispatch("check", current)
					}
				})
				return
			}
			m.refresh("")
		})
	}()
}

// Only stable operation IDs go into the shared Windows log. The original
// message, including any user-provided paths, stays in the dialog.
func reportGUIError(operation string, err error) {
	_ = eventlog.Write(eventlog.GUIFailed, eventlog.GUIFailure(operation, err))
}

func showError(w *mygo.Window, operation string, err error) {
	reportGUIError(operation, err)
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: w, Title: "Backrun", Type: mygo.MessageError, Message: err.Error(), Buttons: []string{i18n.Text().GUIOK}})
}

func confirm(w *mygo.Window, message, detail, action string) bool {
	r, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: w, Title: "Backrun", Type: mygo.MessageWarning, Message: message, Detail: detail,
		Buttons: []string{action, i18n.Text().GUICancel}, DefaultButton: 1, CancelButton: 1,
	})
	if err != nil {
		reportGUIError("confirm", err)
		return false
	}
	return r.Button == 0
}

var xmlFilter = []mygo.FileFilter{{Name: "Backrun XML", Extensions: []string{"xml"}}}

func (m *manager) importXML() {
	msg := i18n.Text()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: m.window, Title: msg.GUIImportTitle, Filters: xmlFilter})
	if err != nil {
		showError(m.window, "choose-import", err)
		return
	}
	if len(paths) == 0 {
		return
	}
	m.busy = msg.GUIReadingXML
	go func() {
		name, cfg, err := taskfile.Read(paths[0], nil)
		m.window.Update(func() {
			m.busy = ""
			if m.window.IsDestroyed() {
				return
			}
			if err != nil {
				showError(m.window, "read-import", err)
				return
			}
			m.openEditor("add", msg.GUIReviewTitle, scheduler.Task{}, newImportEditor(name, cfg))
		})
	}()
}

func (m *manager) exportXML(t scheduler.Task) {
	msg := i18n.Text()
	if !confirm(m.window, fmt.Sprintf(msg.GUIConfirmExport, t.Name), msg.GUIExportHint, msg.GUIContinue) {
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: m.window, Title: msg.GUIExportTitle, DefaultPath: t.Name + ".xml", Filters: xmlFilter})
	if err != nil {
		showError(m.window, "choose-export", err)
		return
	}
	if path == "" {
		return
	}
	m.busy = msg.GUIExportingXML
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
				showError(m.window, "export", err)
				return
			}
			m.message = fmt.Sprintf(msg.GUIExported, path)
		})
	}()
}
