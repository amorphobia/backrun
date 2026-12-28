package desktop

import (
	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type editDialog struct {
	parent   *manager
	window   *mygo.Window
	form     *taskEditor
	original scheduler.Task
	saving   bool
}

func (m *manager) openEditor(title string, original scheduler.Task, form *taskEditor) {
	d := &editDialog{parent: m, original: original, form: form}
	m.editing = true
	d.window = mygo.NewWindow(mygo.WindowOptions{
		Title: title, Parent: m.window, Modal: true, DisableMinimize: true, SkipTaskbar: true,
		Width: 660, Height: 556, MinWidth: 550, MinHeight: 360, Content: ui.View(d.view),
	})
	d.window.OnClose(func(e *mygo.CloseEvent) {
		if d.saving || (form.dirty() && !confirm(d.window, "放弃未保存的更改？", "关闭后将丢失此窗口中的修改。", "放弃更改")) {
			e.PreventDefault()
		}
	})
	d.window.OnClosed(func() {
		m.editing = false
		m.window.Invalidate()
	})
}

func (d *editDialog) view(c *ui.Context) {
	applyTheme(c, isModern())
	t := c.Theme()
	ui.Column(c).Fill().Padding(12, 14, 0, 14).Disabled(d.saving).Children(func() {
		ui.Column(c).Grow(1).FillWidth().Background(paper(c)).Radius(t.Radius).Children(func() {
			d.form.view(c, d.window)
		})
		ui.Row(c).FillWidth().Padding(12, 0).Gap(8).Shrink(0).Children(func() {
			hint := "保存后可手动启动任务"
			switch {
			case d.saving:
				hint = "正在保存…"
			case d.original.Active():
				hint = "当前进程继续运行，进程配置下次启动时生效"
			case d.original.Name != "":
				hint = "进程配置下次启动时生效"
			}
			ui.Text(c, hint).Grow(1).TextColor(t.TextMuted).FontSize(12)
			save := ui.PrimaryButton(c, "保存").Width(78).Height(30).Clicked()
			cancel := ui.Button(c, "取消").Width(78).Height(30).Clicked()
			if d.saving {
				return
			}
			switch {
			case save || c.Shortcut(ui.Ctrl, ui.KeyS):
				d.window.Update(d.save)
			case cancel || c.Shortcut(0, ui.KeyEscape):
				d.window.Update(d.window.Close)
			}
		})
	})
}

func (d *editDialog) savedMessage(name string, cfg config.Config) string {
	// Older supervisors cannot report whether the saved settings match.
	// Only advise on the edit we just made, without inferring a live diff.
	live := d.parent.instances[name]
	if d.original.Active() && (live == nil || live.ConfigState == instance.ConfigUnknown) &&
		len(instance.ChangedKeys(d.original.Config, cfg)) > 0 {
		return "已保存，重启“" + name + "”可应用本次修改"
	}
	return "已保存“" + name + "”"
}

func (d *editDialog) save() {
	if d.saving || d.window.IsDestroyed() {
		return
	}
	name, cfg, err := d.form.result()
	if err != nil {
		showError(d.window, "校验任务配置", err)
		return
	}
	action := "edit"
	if d.original.Name == "" {
		action = "add"
	}
	d.saving = true
	go func() {
		s, err := core.Open(action, name)
		if err == nil {
			if action == "edit" {
				err = s.SaveConfig(d.original, cfg)
			} else {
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
				return
			}
			d.window.Destroy()
			d.parent.message = d.savedMessage(name, cfg)
			d.parent.refresh(name)
		})
	}()
}
