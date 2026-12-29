package desktop

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/logfile"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type outputOp func(owner uintptr, path string) error

type outputActions struct {
	lookup func(string, *outputApps)
	open   func(string, outputOp)
	cache  *outputCache
}

// The window owns the lists. Workers share icons across the default editor and
// all extensions. Each manual refresh gets its own cache, including in-flight work.
type outputCache struct {
	lists map[string]*outputApps
	icons sync.Map // normalized Shell path -> func() outputIcon
}

type outputApp struct {
	logfile.Application
	icon outputIcon
}

type outputIcon struct {
	button *ui.Bitmap
	menu   *mygo.MenuIcon
}

type outputApps struct {
	list    []outputApp
	err     error
	loading bool
}

func (cache *outputCache) icon(path string) outputIcon {
	if path == "" {
		return outputIcon{}
	}
	load, _ := cache.icons.LoadOrStore(strings.ToLower(path), sync.OnceValue(func() outputIcon {
		data, err := mygo.Shell.FileIcon(path, 32)
		if err != nil {
			return outputIcon{}
		}
		button, _ := ui.DecodeBitmap(data)
		menu, _ := mygo.NewMenuIcon(data, false)
		return outputIcon{button, menu}
	}))
	return load.(func() outputIcon)()
}

// Empty path identifies the default text editor. Resolve other associations
// only on demand, when the user opens the corresponding menu.
func (cache *outputCache) load(path string) outputApps {
	var apps []logfile.Application
	var err error
	if path == "" {
		var app logfile.Application
		app, err = logfile.DefaultApplication()
		if err == nil {
			apps = []logfile.Application{app}
		}
	} else {
		apps, err = logfile.Applications(path)
	}
	out := outputApps{err: err}
	for _, app := range apps {
		out.list = append(out.list, outputApp{app, cache.icon(app.IconPath())})
	}
	return out
}

func (o *outputActions) request(path string) *outputApps {
	if o.cache == nil {
		o.cache = &outputCache{lists: make(map[string]*outputApps)}
	}
	key := ""
	if path != "" {
		key = strings.ToLower(filepath.Ext(path))
		if len(key) <= 1 {
			key = ".txt"
		}
	}
	result := o.cache.lists[key]
	if result == nil || (path != "" && result.err != nil) {
		result = &outputApps{loading: true}
		o.cache.lists[key] = result
		o.lookup(path, result)
	}
	return result
}

func (m *manager) lookupOutputApps(path string, result *outputApps) {
	w := m.window
	if w == nil {
		return
	}
	cache := m.outputs.cache
	go func() {
		apps := cache.load(path)
		w.Update(func() {
			if !w.IsDestroyed() {
				*result = apps
			}
		})
	}()
}

func (m *manager) openOutput(path string, op outputOp) {
	// The shell can run a nested message loop. Leave the current UI frame first.
	m.window.Update(func() {
		if m.window.IsDestroyed() || m.busy != "" || m.editing {
			return
		}
		if err := op(m.window.NativeHandle(), path); err != nil {
			showError(m.window, "open-output", err)
		}
	})
}

type outputMenu struct {
	open bool
	apps *outputApps
}

func (m *manager) outputRow(c *ui.Context, task scheduler.Task, key, label, path string) {
	msg := i18n.Text()
	t := c.Theme()
	disabled := m.busy != "" || !logfile.Configured(path)
	var editor outputApp
	if !disabled {
		if defaults := m.outputs.request(""); len(defaults.list) > 0 {
			editor = defaults.list[0]
		}
	}
	row := ui.Row(c.Key(key+path)).FillWidth().Padding(3, 0).Gap(8)
	state := ui.Local(row, "menu", func() outputMenu { return outputMenu{} })
	row.Children(func() {
		ui.Text(c, label).Width(labelWidth(c, 82)).Shrink(0).TextColor(t.TextMuted)
		ui.Text(c, cmp.Or(path, "NUL")).Grow(1).Basis(0).MinWidth(0).Selectable()
		ui.Row(c).Shrink(0).Gap(0).Disabled(disabled).Children(func() {
			open := ui.Button(c, "").Label(fmt.Sprintf(msg.GUIOpenStream, label)).MinWidth(66).Height(26).
				Padding(0, 8).Radius(t.Radius, 0, 0, t.Radius)
			if editor.Name != "" {
				open.Tooltip(fmt.Sprintf(msg.GUIOpenUsing, editor.Name))
			}
			open.Children(func() {
				if editor.icon.button != nil {
					ui.Image(c, editor.icon.button).Size(16, 16)
				}
				ui.Text(c, msg.GUIOpen).SingleLine()
			})
			if open.Clicked() {
				op := logfile.OpenDefault
				if editor.Name != "" {
					op = editor.Open
				}
				m.outputs.open(path, op)
			}
			ui.PopoverMenuButton(c, "", func(menu *ui.Menu) {
				// Keep a failed lookup visible until the next opening.
				if state.apps == nil {
					state.apps = m.outputs.request(path)
				}
				m.outputMenu(c, menu, path, state.apps)
			}, ui.PopoverMenuButtonOptions{
				Open: &state.open, At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
			}).Label(fmt.Sprintf(msg.GUIStreamOpenWith, label)).Tooltip(msg.GUIOpenWith).Size(26, 26).Padding(0).
				BorderWidth(1, 1, 1, 0).Radius(0, t.Radius, t.Radius, 0)
			if !state.open {
				state.apps = nil
			}
		})
	})
	if d := m.instances[task.Name]; m.restartPending(task) && slices.Contains(d.ChangedKeys, key) {
		ui.Text(c, fmt.Sprintf(msg.GUIStreamPending, label)).
			FillWidth().TextColor(t.Warning).FontSize(12).Padding(0, 0, 5, labelWidth(c, 82)+8)
	}
}

func (m *manager) outputMenu(c *ui.Context, menu *ui.Menu, path string, apps *outputApps) {
	msg := i18n.Text()
	menu.MaxWidth(300)
	switch {
	case apps.loading:
		menu.Item(msg.GUIFindingApps).Disabled(true)
	case apps.err != nil:
		menu.Item(msg.GUIAppsFailed).Disabled(true).Tooltip(apps.err.Error())
	}
	for i, app := range apps.list {
		if menu.Item(app.Name).ID("app:" + strconv.Itoa(i)).Icon(app.icon.menu).Tooltip(app.Name).Chosen() {
			m.outputs.open(path, app.Open)
		}
	}
	if menu.Item(msg.GUIChooseApp).ID("choose").Chosen() {
		m.outputs.open(path, logfile.Choose)
	}
	menu.Separator()
	if menu.Item(msg.GUIReveal).ID("reveal").Chosen() {
		m.outputs.open(path, logfile.Reveal)
	}
	if menu.Item(msg.GUICopyPath).ID("copy").Chosen() {
		c.WriteClipboardThen(path, func(err error) {
			m.message = msg.GUIPathCopied
			if err != nil {
				m.message = fmt.Sprintf(msg.GUICopyFailed, err)
			}
		})
	}
}
