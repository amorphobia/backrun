package desktop

import (
	"fmt"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/logfile"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type editDialog struct {
	parent   *manager
	window   *mygo.Window
	action   string
	form     *taskEditor
	original scheduler.Task
	newName  string
	saving   bool
}

func (m *manager) openEditor(action, title string, original scheduler.Task, form *taskEditor) {
	msg := i18n.Text()
	d := &editDialog{parent: m, action: action, original: original, form: form}
	m.editing = true
	opts := mygo.WindowOptions{
		Title: title, Parent: m.window, Modal: true, DisableMinimize: true, SkipTaskbar: true,
		Width: 660, Height: 556, MinWidth: 550, MinHeight: 360, Content: ui.View(d.view),
	}
	if action == "rename" {
		opts.Width, opts.Height, opts.MinWidth, opts.MinHeight = 480, 236, 430, 222
	}
	d.window = mygo.NewWindow(opts)
	d.window.OnClose(func(e *mygo.CloseEvent) {
		if d.saving || (d.dirty() && !confirm(d.window, msg.GUIDiscardTitle, msg.GUIDiscardHint, msg.GUIDiscard)) {
			e.PreventDefault()
		}
	})
	d.window.OnClosed(func() {
		m.editing = false
		m.window.Invalidate()
	})
}

func (d *editDialog) dirty() bool {
	if d.action == "rename" {
		return d.newName != ""
	}
	return d.form.dirty()
}

func (d *editDialog) view(c *ui.Context) {
	applyTheme(c, isModern())
	d.content(c)
}

func (d *editDialog) content(c *ui.Context) {
	msg := i18n.Text()
	t := c.Theme()
	ui.Column(c).Fill().Padding(12, 14, 0, 14).Disabled(d.saving).Children(func() {
		ui.Column(c).Grow(1).FillWidth().Background(paper(c)).Radius(t.Radius).Children(func() {
			if d.action != "rename" {
				d.form.view(c, d.window)
				return
			}
			ui.Scroll(c).Fill().Padding(16).Gap(10).Children(func() {
				editorField(c, msg.GUICurrentName, func() {
					ui.Text(c, d.original.Name).Grow(1).SingleLine().Tooltip(d.original.Name)
				})
				editorField(c, msg.GUINewName, func() {
					ui.TextInput(c, &d.newName).Label(msg.GUINewName).AutoFocus().Grow(1)
				})
				editorHint(c, msg.GUIRenameEvents)
			})
		})
		ui.Row(c).FillWidth().Padding(12, 0).Gap(8).Shrink(0).Children(func() {
			label, hint, disabled := d.footer()
			if d.saving {
				hint = msg.GUISaving
			}
			ui.Text(c, hint).Grow(1).TextColor(t.TextMuted).FontSize(12)
			save := ui.PrimaryButton(c, label).Width(78).Height(30).Disabled(disabled).Clicked()
			cancel := ui.Button(c, msg.GUICancel).Width(78).Height(30).Clicked()
			if d.saving {
				return
			}
			switch {
			case !disabled && (save || c.Shortcut(ui.Ctrl, ui.KeyS) || d.action == "rename" && c.Shortcut(0, ui.KeyEnter)):
				d.window.Update(d.save)
			case cancel || c.Shortcut(0, ui.KeyEscape):
				d.window.Update(d.window.Close)
			}
		})
	})
}

func (d *editDialog) footer() (label, hint string, disabled bool) {
	msg := i18n.Text()
	switch d.action {
	case "copy", "rename":
		label, name := msg.GUIRename, d.newName
		if d.action == "copy" {
			label, name = msg.GUICopy, d.form.name
			switch {
			case name == "" && d.form.page != pageBasic:
				hint = msg.GUINewNameHint
			case logfile.Configured(d.original.Config.Stdout) || logfile.Configured(d.original.Config.Stderr):
				hint = msg.GUICopyStreams
			}
		}
		if name != "" && config.ValidateNewName(d.original.Name, name) != nil {
			if strings.EqualFold(name, d.original.Name) {
				return label, msg.GUISameName, true
			}
			return label, msg.GUIInvalidName, true
		}
		return label, hint, name == ""
	case "edit":
		if d.original.Active() {
			return msg.GUISave, msg.GUISaveActive, false
		}
		return msg.GUISave, msg.GUISaveInactive, false
	default:
		return msg.GUISave, msg.GUISaveNew, false
	}
}

func (d *editDialog) savedMessage(name string, cfg config.Config) string {
	msg := i18n.Text()
	switch d.action {
	case "copy":
		return fmt.Sprintf(msg.GUICopied, name)
	case "rename":
		return fmt.Sprintf(msg.GUIRenamed, d.original.Name, name)
	}
	// Older supervisors cannot report whether the saved settings match.
	// Only advise on the edit we just made, without inferring a live diff.
	live := d.parent.instances[name]
	if d.original.Active() && (live == nil || live.ConfigState == instance.ConfigUnknown) &&
		len(instance.ChangedKeys(d.original.Config, cfg)) > 0 {
		return fmt.Sprintf(msg.GUISavedPending, name)
	}
	return fmt.Sprintf(msg.GUISaved, name)
}

func (d *editDialog) result() (string, config.Config, error) {
	if d.action == "rename" {
		return d.newName, config.Config{}, config.ValidateNewName(d.original.Name, d.newName)
	}
	if d.action == "copy" {
		if err := config.ValidateNewName(d.original.Name, d.form.name); err != nil {
			d.form.page = pageBasic
			return "", config.Config{}, err
		}
	}
	return d.form.result()
}

func (d *editDialog) save() {
	if d.saving || d.window.IsDestroyed() {
		return
	}
	name, cfg, err := d.result()
	if err != nil {
		showError(d.window, "validate", err)
		return
	}
	source := d.original.Name
	if d.action == "add" {
		source = name
	}
	d.saving = true
	go func() {
		s, err := core.Open(d.action, source)
		if err == nil {
			switch d.action {
			case "edit":
				err = s.SaveConfig(d.original, cfg)
			case "copy":
				err = s.CopyUnchanged(d.original, name, cfg)
			case "rename":
				err = s.RenameUnchanged(d.original, name)
			case "add":
				err = s.Add(name, cfg)
			}
			s.Close()
		}
		d.window.Update(func() {
			d.saving = false
			if d.window.IsDestroyed() {
				return
			}
			if err != nil {
				showError(d.window, "save", err)
				if d.action == "rename" {
					// A failed rollback may leave both names registered.
					d.parent.refresh("")
				}
				return
			}
			d.window.Destroy()
			d.parent.message = d.savedMessage(name, cfg)
			d.parent.refresh(name)
		})
	}()
}
