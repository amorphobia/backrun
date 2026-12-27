package desktop

import (
	"sync"

	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

// Keep native frames. Only the controls inside the window use a custom theme.
var isModern = sync.OnceValue(func() bool {
	v := windows.RtlGetVersion()
	const workstation = 1
	return v.ProductType == workstation && v.BuildNumber >= 22000
})

func applyTheme(c *ui.Context, modern bool) {
	t := *c.Theme()
	t.Spacing = 3
	t.FontSize = 13 * max(1, c.Preferences().TextScale)
	t.Radius, t.ScrollbarWidth = 0, 11
	if modern {
		t.Radius, t.ScrollbarWidth = 4, 6
	}
	if !c.Preferences().HighContrast {
		if t.Dark {
			t.TextMuted, t.Success, t.Warning = ui.Hex("#c1c4ca"), ui.Hex("#81dda8"), ui.Hex("#ffc282")
			t.Background, t.Surface, t.Border = ui.Hex("#222327"), ui.Hex("#353639"), ui.Hex("#53555a")
			t.SurfaceHover, t.SurfacePressed = ui.Hex("#41434a"), ui.Hex("#464f59")
			t.Accent, t.AccentText = ui.Hex("#60cdff"), ui.Hex("#141414")
			t.AccentHover, t.AccentPressed = ui.Hex("#58bde9"), ui.Hex("#52abd3")
		} else {
			t.TextMuted, t.Success, t.Warning = ui.Hex("#55595f"), ui.Hex("#087344"), ui.Hex("#995000")
			t.Accent, t.AccentHover, t.AccentPressed = ui.Hex("#0067c0"), ui.Hex("#1976c9"), ui.Hex("#005499")
			t.AccentText = ui.Hex("#ffffff")
			t.Background, t.Surface, t.Border = ui.Hex("#f0f0f0"), ui.Hex("#e1e1e1"), ui.Hex("#aeaeae")
			t.SurfaceHover, t.SurfacePressed = ui.Hex("#e5f3ff"), ui.Hex("#cce4fa")
			if modern {
				t.Background, t.Surface, t.Border = ui.Hex("#f1f4f8"), ui.Hex("#ffffff"), ui.Hex("#d7dbe1")
				t.SurfaceHover, t.SurfacePressed = ui.Hex("#e9edf2"), ui.Hex("#e1e6ed")
			}
		}
	}
	c.SetTheme(&t)
}

func paper(c *ui.Context) ui.Color {
	if c.Preferences().HighContrast {
		return c.Theme().Background
	}
	if c.Theme().Dark {
		return ui.Hex("#292a2d")
	}
	return ui.Hex("#ffffff")
}

func tabs(c *ui.Context, current *int, labels ...string) {
	t := c.Theme()
	if t.Radius > 0 {
		ui.Tabs(c, current, labels...).Shrink(0)
		ui.Divider(c)
		return
	}
	parts := ui.TabsBase(c, current, len(labels))
	parts.List.Shrink(0).Children(func() {
		for i, label := range labels {
			tab := parts.Tab(i).Padding(6, 12).Border(1, t.Border)
			switch {
			case i == *current:
				tab.Background(paper(c)).BorderWidth(1, 1, 0, 1).FontWeight(600)
			case tab.Hovered():
				tab.Background(t.SurfaceHover)
			default:
				tab.Background(t.Background)
			}
			tab.Children(func() { ui.Text(c, label).SingleLine() })
		}
	})
}
