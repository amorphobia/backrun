package desktop

import (
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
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
		if d.saving || (d.dirty() && !confirm(d.window, "放弃未保存的更改？", "关闭后将丢失此窗口中的修改。", "放弃更改")) {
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
	t := c.Theme()
	ui.Column(c).Fill().Padding(12, 14, 0, 14).Disabled(d.saving).Children(func() {
		ui.Column(c).Grow(1).FillWidth().Background(paper(c)).Radius(t.Radius).Children(func() {
			if d.action != "rename" {
				d.form.view(c, d.window)
				return
			}
			ui.Scroll(c).Fill().Padding(16).Gap(10).Children(func() {
				editorField(c, "当前名称", func() {
					ui.Text(c, d.original.Name).Grow(1).SingleLine().Tooltip(d.original.Name)
				})
				editorField(c, "新名称", func() {
					ui.TextInput(c, &d.newName).Label("新名称").AutoFocus().Grow(1)
				})
				editorHint(c, "重命名前的事件记录仍需按原任务名称查询。")
			})
		})
		ui.Row(c).FillWidth().Padding(12, 0).Gap(8).Shrink(0).Children(func() {
			label, hint, disabled := d.footer()
			if d.saving {
				hint = "正在保存…"
			}
			ui.Text(c, hint).Grow(1).TextColor(t.TextMuted).FontSize(12)
			save := ui.PrimaryButton(c, label).Width(78).Height(30).Disabled(disabled).Clicked()
			cancel := ui.Button(c, "取消").Width(78).Height(30).Clicked()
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
	switch d.action {
	case "copy", "rename":
		label, name := "重命名", d.newName
		if d.action == "copy" {
			label, name = "复制", d.form.name
			switch {
			case name == "" && d.form.page != pageBasic:
				hint = "请在“基本设置”中填写新任务名称"
			case logfile.Configured(d.original.Config.Stdout) || logfile.Configured(d.original.Config.Stderr):
				hint = "副本默认共用原任务的日志文件，可在“标准流”中修改。"
			}
		}
		if name != "" && config.ValidateNewName(d.original.Name, name) != nil {
			if strings.EqualFold(name, d.original.Name) {
				return label, "请使用不同名称，不能只改大小写", true
			}
			return label, "请检查新名称的长度、字符和首尾空白", true
		}
		return label, hint, name == ""
	case "edit":
		if d.original.Active() {
			return "保存", "当前进程继续运行，进程配置下次启动时生效", false
		}
		return "保存", "进程配置下次启动时生效", false
	default:
		return "保存", "保存后可手动启动任务", false
	}
}

func (d *editDialog) savedMessage(name string, cfg config.Config) string {
	switch d.action {
	case "copy":
		return "已复制为“" + name + "”"
	case "rename":
		return "已将“" + d.original.Name + "”重命名为“" + name + "”"
	}
	// Older supervisors cannot report whether the saved settings match.
	// Only advise on the edit we just made, without inferring a live diff.
	live := d.parent.instances[name]
	if d.original.Active() && (live == nil || live.ConfigState == instance.ConfigUnknown) &&
		len(instance.ChangedKeys(d.original.Config, cfg)) > 0 {
		return "已保存，重启“" + name + "”可应用本次修改"
	}
	return "已保存“" + name + "”"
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
		showError(d.window, "校验任务配置", err)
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
				showError(d.window, "保存任务配置", err)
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
