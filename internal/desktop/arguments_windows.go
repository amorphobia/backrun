package desktop

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/amorphobia/backrun/internal/winargs"
	"github.com/egoist/mygo/ui"
)

// Only one of line and items is active. Non-nil items can represent both
// zero arguments and an arbitrary number of empty strings.
type argumentEditor struct {
	original []string
	line     string
	items    []*string
	pending  *argumentImport
}

type argumentImport struct {
	text string
	mode int
}

const (
	importCommand = iota
	importLines
	importSingle
)

func (p *argumentImport) preview() ([]string, error) {
	if p.text == "" {
		return nil, errors.New("请先输入要导入的内容")
	}
	if p.mode == importSingle {
		return []string{p.text}, nil
	}
	lines := strings.Split(normalizeBreaks.Replace(p.text), "\n")
	if p.mode == importLines {
		return lines, nil
	}
	return winargs.Parse(strings.Join(lines, " "))
}

func formatArguments(args []string) string { return winargs.Format(args) }

func newArgumentEditor(args []string) *argumentEditor {
	e := &argumentEditor{original: args}
	e.set(args, false)
	return e
}

func hasBreak(s string) bool { return strings.ContainsAny(s, "\r\n") }

func (e *argumentEditor) set(args []string, individual bool) {
	e.items, e.line = nil, ""
	if individual || slices.ContainsFunc(args, hasBreak) {
		e.items = make([]*string, len(args))
		for i, s := range args {
			e.items[i] = &s
		}
	} else {
		e.line = formatArguments(args)
	}
}

func (e *argumentEditor) values() ([]string, error) {
	if e.pending != nil {
		return nil, errors.New("请先确认或取消启动参数的多行导入")
	}
	if e.items == nil {
		return winargs.Parse(e.line)
	}
	args := make([]string, len(e.items))
	for i, item := range e.items {
		args[i] = *item
	}
	return args, nil
}

func (e *argumentEditor) dirty() bool {
	args, err := e.values()
	return err != nil || !slices.Equal(e.original, args)
}

func (e *argumentEditor) paste(s string) bool {
	if !hasBreak(s) {
		return false
	}
	e.pending = &argumentImport{text: s}
	return true
}

func (e *argumentEditor) view(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if e.pending != nil {
			e.importView(c)
			return
		}
		args, err := e.values()
		multiline := slices.ContainsFunc(args, hasBreak)
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, "启动参数")
			ui.Spacer(c)
			if ui.Button(c, "多行导入…").Clicked() {
				e.pending = &argumentImport{}
			}
			label := "逐项编辑"
			if e.items != nil {
				label = "单行输入"
			}
			if ui.Button(c, label).Disabled(err != nil || multiline).Clicked() {
				e.set(args, e.items == nil)
			}
		})
		if e.items == nil {
			ui.TextInput(c.Key("command"), &e.line).Label("启动参数命令行").FillWidth().
				Placeholder("输入目标程序的参数").Invalid(err != nil).OnPaste(e.paste)
		} else {
			e.listView(c, multiline)
		}
		argumentPreview(c, args, err)
	})
}

// MyGo normalizes pasted CRLF to LF in TextArea. Preserve the original bytes
// for literal values (including the "whole text" import option).
func literalArea(c *ui.Context, text *string) ui.Element {
	// The input publishes its own buffer after a paste callback returns.
	// Bind a local copy so that this cannot overwrite our literal paste.
	value := *text
	field := ui.TextArea(c, &value)
	if field.Changed() {
		*text = value
	}
	caret := ui.Local(field, "paste-caret", func() int { return 0 })
	if *caret > 0 {
		field.SetTextSelection(*caret, *caret)
		*caret = 0
	}
	start, end := field.TextSelection()
	return field.OnPaste(func(s string) bool {
		if !strings.Contains(s, "\r\n") {
			return false
		}
		r := []rune(*text)
		*text = string(r[:min(start, len(r))]) + s + string(r[min(end, len(r)):])
		*caret = start + utf8.RuneCountInString(s)
		return true
	})
}

func (e *argumentEditor) listView(c *ui.Context, multiline bool) {
	var change func()
	for i, item := range e.items {
		ui.Row(c.Key(item)).FillWidth().Gap(5).Children(func() {
			ui.Text(c, strconv.Itoa(i+1)).MinWidth(20).TextColor(c.Theme().TextMuted)
			literalArea(c, item).Grow(1).MinWidth(0).MinHeight(28).Lines(1, 4).
				Label(fmt.Sprintf("第 %d 个参数", i+1)).Placeholder("空字符串")
			if ui.Button(c, "上移").Disabled(i == 0).Clicked() {
				change = func() { e.items[i-1], e.items[i] = item, e.items[i-1] }
			}
			if ui.Button(c, "下移").Disabled(i == len(e.items)-1).Clicked() {
				change = func() { e.items[i+1], e.items[i] = item, e.items[i+1] }
			}
			if ui.Button(c, "删除").Clicked() {
				change = func() { e.items = slices.Delete(e.items, i, i+1) }
			}
		})
	}
	if change != nil {
		change()
	}
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		if ui.Button(c, "添加参数").Clicked() {
			e.items = append(e.items, new(string))
		}
		hint := "每项按原文传入，清空内容会保留一个空参数。"
		if multiline {
			hint = "已保留参数内的换行。移除换行后可切回单行输入。"
		}
		ui.Text(c, hint).Grow(1).MinWidth(0).FontSize(12).TextColor(c.Theme().TextMuted)
	})
}

func (e *argumentEditor) importView(c *ui.Context) {
	p := e.pending
	ui.Text(c, "启动参数 · 多行导入")
	literalArea(c.Key(p), &p.text).Label("要导入的内容").Lines(2, 6).FillWidth()
	ui.RadioGroup(c, func() {
		ui.Radio(c, &p.mode, importCommand, "换行转空格后解析")
		ui.Radio(c, &p.mode, importLines, "每行原样作为一项")
		ui.Radio(c, &p.mode, importSingle, "整体作为一项")
	}).Row().Wrap().FillWidth().Gap(12).Label("多行导入方式")
	args, err := p.preview()
	argumentPreview(c, args, err)
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, "确认后替换当前全部参数").FontSize(12).TextColor(c.Theme().TextMuted)
		ui.Spacer(c)
		if ui.PrimaryButton(c, "替换全部").Disabled(err != nil).Clicked() {
			e.set(args, e.items != nil)
			e.pending = nil
		}
		if ui.Button(c, "取消导入").Clicked() {
			e.pending = nil
		}
	})
}

func argumentPreview(c *ui.Context, args []string, err error) {
	t := c.Theme()
	if err != nil {
		ui.Text(c, err.Error()).FillWidth().TextColor(t.Danger)
		return
	}
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		ui.Text(c, fmt.Sprintf("%d 个参数", len(args))).TextColor(t.TextMuted).FontSize(12)
		for i, s := range args {
			ui.Text(c, fmt.Sprintf("%d  %s", i+1, visibleArgument(s))).
				FontSize(12).Padding(3, 7).Background(t.Surface).Border(1, t.Border).
				Radius(t.Radius).MaxWidthPercent(100)
		}
	})
}

var (
	normalizeBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")
	visibleSpace    = strings.NewReplacer("\r", "␍", "\n", "␊", "\t", "⇥")
)

func visibleArgument(s string) string {
	if s == "" {
		return "（空字符串）"
	}
	start := len(s) - len(strings.TrimLeft(s, " "))
	end := start + len(strings.TrimRight(s[start:], " "))
	return strings.Repeat("␠", start) + visibleSpace.Replace(s[start:end]) + strings.Repeat("␠", len(s)-end)
}
