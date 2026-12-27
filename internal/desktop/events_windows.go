package desktop

import (
	"fmt"
	"time"

	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/egoist/mygo/ui"
)

const eventLimit = 50

const (
	eventsCurrent = iota
	eventsAll
	eventsSystem
)

type eventPanel struct {
	scope   int
	loading bool
	current *eventResult
	read    func(eventlog.Query, func([]eventlog.Entry, error))
}

type eventResult struct {
	query   eventlog.Query
	entries []eventlog.Entry
	err     error
}

func (m *manager) readEvents(query eventlog.Query, done func([]eventlog.Entry, error)) {
	w := m.window
	go func() {
		entries, err := eventlog.Read(query)
		w.Update(func() {
			if !w.IsDestroyed() {
				done(entries, err)
			}
		})
	}()
}

func (p *eventPanel) toolbar(c *ui.Context, name string) {
	ui.Row(c).FillWidth().Shrink(0).Padding(6, 0).Gap(6).Children(func() {
		if name == "" {
			// Without a selected task the first segment is "all".
			index := max(0, p.scope-eventsAll)
			ui.Segmented(c, &index, "全部事件", "程序事件").Label("事件范围")
			p.scope = eventsAll + index
		} else {
			ui.Segmented(c, &p.scope, "当前任务", "全部事件", "程序事件").Label("事件范围")
		}
		ui.Spacer(c)
		ui.Text(c, fmt.Sprintf("最近 %d 条", eventLimit)).TextColor(c.Theme().TextMuted).FontSize(12)
		if ui.Button(c, "刷新事件").Disabled(p.loading).Clicked() {
			p.current = nil
		}
	})
	query := eventlog.Query{System: p.scope == eventsSystem, Limit: eventLimit}
	if p.scope == eventsCurrent {
		query.Name = name
	}
	if p.current != nil && p.current.query != query {
		p.current = nil
	}
	// Keep at most one Application log query in flight. Changing the filter
	// detaches its result, and the next frame will read the latest selection.
	if p.current == nil && !p.loading {
		q := &eventResult{query: query}
		p.current, p.loading = q, true
		p.read(query, func(entries []eventlog.Entry, err error) {
			q.entries, q.err = entries, err
			p.loading = false
		})
	}
}

func (p *eventPanel) view(c *ui.Context) {
	t := c.Theme()
	q := p.current
	switch {
	case p.loading:
		ui.Text(c, "正在读取事件…").TextColor(t.TextMuted)
	case q.err != nil:
		ui.Text(c, "无法读取事件记录").TextColor(t.Danger)
		ui.Text(c, q.err.Error()).FillWidth().Selectable()
	case len(q.entries) == 0:
		ui.Text(c, "暂无事件记录").TextColor(t.TextMuted)
	default:
		for i, e := range q.entries {
			if i != 0 {
				ui.Divider(c)
			}
			color := t.Text
			switch e.Level {
			case "error":
				color = t.Danger
			case "warning":
				color = t.Warning
			}
			ui.Row(c).FillWidth().Gap(10).Padding(6, 0, 2, 0).Children(func() {
				ui.Text(c, e.Time.Local().Format(time.DateTime)).TextColor(t.TextMuted)
				ui.Text(c, e.LevelText()).TextColor(color)
				ui.Text(c, fmt.Sprintf("ID %d", e.ID)).TextColor(t.TextMuted)
				if p.scope == eventsAll {
					source := "任务 · " + e.Name
					if e.Scope == "system" {
						source = "程序 · Backrun"
					}
					ui.Text(c, source).Grow(1).Basis(0).SingleLine().Tooltip(source)
				}
			})
			ui.Text(c, e.Message).FillWidth().Selectable().Padding(0, 0, 6, 0)
		}
	}
}
