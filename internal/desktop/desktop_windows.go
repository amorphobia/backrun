// Package desktop owns the no-argument UI. It does not open Task Scheduler.
package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func Show() error {
	mygo.App.SetMenu(nil)
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:         "Backrun",
			Width:         480,
			Height:        168,
			DisableResize: true,
			Content:       ui.View(placeholder),
		})
	})
	return mygo.App.Run()
}

func placeholder(c *ui.Context) {
	ui.Column(c).Fill().Center().Gap(20).Children(func() {
		ui.Text(c, "图形界面尚在开发中，请在终端运行 backrun --help。").FontSize(15)
		if ui.PrimaryButton(c, "关闭").Width(96).Clicked() || c.Shortcut(0, ui.KeyEscape) {
			mygo.App.Quit()
		}
	})
}
