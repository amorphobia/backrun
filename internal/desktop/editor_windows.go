package desktop

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	pageBasic = iota
	pageRestart
	pageStreams
	pageEnvironment
)

// Each rule owns a stable control identity, even when an earlier row is
// deleted. A masked value is never sent to the renderer until revealed.
type editorRule struct {
	name, action, value string
	reveal              bool
}

func envAction(v config.EnvVar) string {
	switch {
	case v.Unset:
		return "屏蔽"
	case v.Expand:
		return "展开"
	default:
		return "设置"
	}
}

func (r *editorRule) setting() config.EnvVar {
	if r.action == "屏蔽" {
		return config.EnvVar{Name: r.name, Unset: true}
	}
	return config.EnvVar{Name: r.name, Value: r.value, Expand: r.action == "展开"}
}

type taskEditor struct {
	originalName, name string
	fixedName          bool
	original, draft    config.Config
	logonDelay         logonDelayInput
	stop               stopInput
	args               *argumentEditor
	rules              []*editorRule
	backoff, limited   restartToggle
	page               int
}

func newTaskEditor(name string, cfg config.Config) *taskEditor {
	e := &taskEditor{
		originalName: name, name: name, fixedName: name != "",
		original: cfg, draft: cfg, args: newArgumentEditor(slices.Clone(cfg.Arguments)),
		logonDelay: newLogonDelayInput(cfg.AutostartDelay),
		stop:       newStopInput(cfg),
		backoff:    newRestartToggle(cfg.RestartMaxDelay != "", "1m"),
		limited:    newRestartToggle(cfg.Limit() > 0, "5"),
	}
	for _, v := range cfg.Environment {
		e.rules = append(e.rules, &editorRule{name: v.Name, action: envAction(v), value: v.Value})
	}
	return e
}

func newImportEditor(name string, cfg config.Config) *taskEditor {
	e := newTaskEditor(name, cfg)
	e.fixedName = false
	return e
}

func (e *taskEditor) dirty() bool {
	method, timeout, err := e.stop.values(e.original)
	if err != nil || method != e.original.StopMethod || timeout != e.original.StopTimeout {
		return true
	}
	delay, err := e.logonDelay.duration()
	if err != nil || delay != e.original.AutostartDelay ||
		e.name != e.originalName || e.args.dirty() || !reflect.DeepEqual(e.draft, e.original) ||
		e.backoff.enabled != (e.original.RestartMaxDelay != "") || e.limited.enabled != (e.original.Limit() > 0) ||
		len(e.rules) != len(e.original.Environment) {
		return true
	}
	for i, r := range e.rules {
		if r.setting() != e.original.Environment[i] {
			return true
		}
	}
	return false
}

// Build a detached snapshot. Resolve paths and validate durations with the
// same functions used by add, before any scheduler work begins.
func (e *taskEditor) result() (string, config.Config, error) {
	fail := func(page int, err error) (string, config.Config, error) {
		e.page = page
		return "", config.Config{}, err
	}
	if err := config.ValidateName(e.name); err != nil {
		return fail(pageBasic, err)
	}
	args, err := e.args.values()
	if err != nil {
		return fail(pageBasic, err)
	}
	d := e.draft
	cfg, err := config.New(d.Executable, args)
	if err != nil {
		return fail(pageBasic, err)
	}
	// A valid path loaded from XML may deliberately retain its original
	// spelling (including a trailing separator). Only resolve relative input.
	if filepath.IsAbs(d.Executable) {
		cfg.Executable = d.Executable
	}
	cfg.Autostart = d.Autostart
	cfg.AutostartDelay, err = e.logonDelay.duration()
	if err != nil {
		return fail(pageBasic, err)
	}
	if err := e.validateRestart(); err != nil {
		return fail(pageRestart, err)
	}
	cfg.Restart, cfg.RestartDelay = d.Restart, d.RestartDelay
	cfg.RestartMaxDelay, cfg.RestartLimit, cfg.RestartResetAfter = d.RestartMaxDelay, d.RestartLimit, d.RestartResetAfter
	cfg.StopMethod, cfg.StopTimeout, err = e.stop.values(e.original)
	if err != nil {
		return fail(pageRestart, err)
	}
	for _, opt := range []struct {
		page       int
		key, value string
		path       *string
	}{
		{pageBasic, "description", d.Description, nil},
		{pageBasic, "working-directory", d.WorkingDirectory, &cfg.WorkingDirectory},
		{pageStreams, "stdin", d.Stdin, &cfg.Stdin},
		{pageStreams, "stdout", d.Stdout, &cfg.Stdout},
		{pageStreams, "stderr", d.Stderr, &cfg.Stderr},
	} {
		if opt.value == "" || opt.page == pageStreams && strings.EqualFold(opt.value, "NUL") {
			continue
		}
		cfg, err = cfg.With(opt.key, &opt.value)
		if err != nil {
			return fail(opt.page, err)
		}
		if opt.path != nil && filepath.IsAbs(opt.value) {
			*opt.path = opt.value
		}
	}
	seen := make(map[string]int)
	for i, r := range e.rules {
		if err := config.ValidateEnvName(r.name); err != nil {
			return fail(pageEnvironment, fmt.Errorf("第 %d 条规则无效，%w", i+1, err))
		}
		key := config.EnvNameKey(r.name)
		if n := seen[key]; n != 0 {
			return fail(pageEnvironment, fmt.Errorf("第 %d 条和第 %d 条环境变量规则重名，名称不区分大小写", n, i+1))
		}
		seen[key] = i + 1
		cfg.Environment = append(cfg.Environment, r.setting())
	}
	if err := cfg.Validate(); err != nil {
		return fail(pageEnvironment, err)
	}
	return e.name, cfg, nil
}

func (e *taskEditor) view(c *ui.Context, w *mygo.Window) {
	tabs(c, &e.page, "基本设置", "重启与停止", "标准流", "环境变量")
	body := ui.Scroll(c.Key(e.page)).Grow(1).FillWidth().Padding(16).Gap(11)
	if _, h := c.Size(); e.page == pageRestart || e.page == pageBasic && h < 410 {
		body.Padding(10, 16).Gap(6)
	}
	body.Children(func() {
		switch e.page {
		case pageBasic:
			e.basic(c, w)
		case pageRestart:
			e.restart(c)
			ui.Divider(c)
			e.stop.view(c, e.original)
		case pageStreams:
			e.streams(c, w)
		case pageEnvironment:
			e.environment(c)
		}
	})
}

func editorField(c *ui.Context, label string, controls func()) {
	ui.Row(c.Key(label)).FillWidth().Gap(8).Children(func() {
		ui.Text(c, label).Width(74).Shrink(0)
		controls()
	})
}

func editorHint(c *ui.Context, text string) {
	ui.Text(c, text).FillWidth().TextColor(c.Theme().TextMuted).FontSize(12)
}

func (e *taskEditor) basic(c *ui.Context, w *mygo.Window) {
	editorField(c, "任务名称", func() {
		field := ui.TextInput(c, &e.name).Label("任务名称").Grow(1).ReadOnly(e.fixedName)
		if e.fixedName {
			field.TextColor(c.Theme().TextMuted).Tooltip("停止任务后可在主窗口重命名")
		} else {
			field.AutoFocus()
		}
	})
	editorField(c, "任务说明", func() {
		literalArea(c, &e.draft.Description).Label("任务说明").Placeholder("可选").Grow(1).MinHeight(30).Lines(1, 3)
	})
	editorPath(c, w, "目标程序", &e.draft.Executable, "程序文件路径")
	editorPath(c, w, "工作目录", &e.draft.WorkingDirectory, "留空使用目标程序所在目录")
	e.logonDelay.view(c, &e.draft.Autostart)
	e.args.view(c)
}

func (e *taskEditor) streams(c *ui.Context, w *mygo.Window) {
	editorPath(c, w, "标准输入", &e.draft.Stdin, "NUL")
	editorPath(c, w, "标准输出", &e.draft.Stdout, "NUL")
	editorPath(c, w, "标准错误", &e.draft.Stderr, "NUL")
	editorHint(c, "留空使用 NUL。浏览可选择已有文件。新日志请直接填写路径，并先创建父目录。")
	editorHint(c, "标准输出和标准错误会追加到指定文件，可共用同一路径。")
}

func editorPath(c *ui.Context, w *mygo.Window, label string, path *string, hint string) {
	editorField(c, label, func() {
		ui.TextInput(c, path).Label(label).Placeholder(hint).Grow(1).Basis(0)
		if ui.Button(c, "浏览…").Label("选择" + label).Width(70).Clicked() {
			go pickEditorPath(w, label, *path, path)
		}
	})
}

// Native dialogs spin a nested message loop. Start them outside the render
// pass and publish a successful choice back on the editor's UI thread.
func pickEditorPath(w *mygo.Window, label, initial string, dst *string) {
	opts := mygo.OpenDialogOptions{
		Parent: w, Title: "选择" + label, DefaultPath: initial, Directory: label == "工作目录",
	}
	if label == "目标程序" {
		opts.Filters = []mygo.FileFilter{
			{Name: "可执行文件", Extensions: []string{"exe"}},
			{Name: "所有文件", Extensions: []string{"*"}},
		}
	}
	files, err := mygo.Dialog.Open(opts)
	if err != nil {
		reportGUIError("选择文件或目录", err)
		mygo.Dialog.Message(mygo.MessageOptions{Parent: w, Type: mygo.MessageError, Message: "选择" + label + "失败", Detail: err.Error()})
	} else if len(files) != 0 {
		w.Update(func() { *dst = files[0] })
	}
}

func (e *taskEditor) environment(c *ui.Context) {
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		if ui.Button(c, "添加变量").Clicked() {
			e.rules = append(e.rules, &editorRule{action: "设置", reveal: true})
		}
		ui.Text(c, "删除规则后恢复继承。变量值以明文保存，请勿存放凭据。").Grow(1).TextColor(c.Theme().TextMuted).FontSize(12)
	})
	if len(e.rules) == 0 {
		editorHint(c, "尚未添加规则，程序将继承监管进程的环境。")
		return
	}
	remove := -1
	for i, r := range e.rules {
		ui.Column(c.Key(r)).FillWidth().Gap(6).Children(func() {
			ui.Row(c).FillWidth().Gap(7).Children(func() {
				ui.TextInput(c, &r.name).Label("变量名").Placeholder("变量名").Grow(1).Basis(0)
				ui.Select(c, &r.action, []string{"设置", "展开", "屏蔽"}).Label("变量操作").MinWidth(80).Width(90)
				caption := "显示值"
				if r.reveal {
					caption = "隐藏值"
				}
				if ui.Button(c, caption).Disabled(r.action == "屏蔽").Width(76).Clicked() {
					r.reveal = !r.reveal
				}
				if ui.Button(c, "删除").Width(60).Clicked() {
					remove = i
				}
			})
			if r.reveal && r.action != "屏蔽" {
				literalArea(c, &r.value).Label("变量值").Placeholder("变量值，允许为空").FillWidth().MinHeight(30).Lines(1, 4)
			}
		})
	}
	if remove >= 0 {
		e.rules = slices.Delete(e.rules, remove, remove+1)
	}
	editorHint(c, "设置保留原文。展开仅使用继承的环境替换一次 %变量名%。屏蔽会移除继承的变量。")
}
