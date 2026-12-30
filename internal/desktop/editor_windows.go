package desktop

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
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

// Keep localized labels at the UI boundary. Drafts contain the same keys
// regardless of the display language.
type option struct{ value, label string }

func optionLabel(value string, options []option) string {
	for _, opt := range options {
		if opt.value == value {
			return opt.label
		}
	}
	return value
}

func selectOption(c *ui.Context, selected *string, options ...option) ui.Element {
	labels := make([]string, len(options))
	var label string
	for i, opt := range options {
		labels[i] = opt.label
		if opt.value == *selected {
			label = opt.label
		}
	}
	field := ui.Select(c, &label, labels)
	if field.Changed() {
		for _, opt := range options {
			if opt.label == label {
				*selected = opt.value
				break
			}
		}
	}
	return field
}

func envAction(v config.EnvVar) string {
	switch {
	case v.Unset:
		return "unset"
	case v.Expand:
		return "expand"
	default:
		return "set"
	}
}

func envOptions() []option {
	msg := i18n.Text()
	return []option{{"set", msg.GUISet}, {"expand", msg.GUIExpand}, {"unset", msg.GUIUnset}}
}

func envLabel(v config.EnvVar) string {
	return optionLabel(envAction(v), envOptions())
}

func (r *editorRule) setting() config.EnvVar {
	if r.action == "unset" {
		return config.EnvVar{Name: r.name, Unset: true}
	}
	return config.EnvVar{Name: r.name, Value: r.value, Expand: r.action == "expand"}
}

type taskEditor struct {
	originalName, name string
	fixedName          bool
	original, draft    config.Config
	logonDelay         logonDelayInput
	stop               stopInput
	logs               logInput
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
		logs:       newLogInput(cfg),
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
	draft := e.draft
	if err := e.logs.apply(&draft, e.original); err != nil {
		return true
	}
	delay, err := e.logonDelay.duration()
	if err != nil || delay != e.original.AutostartDelay ||
		e.name != e.originalName || e.args.dirty() || !reflect.DeepEqual(draft, e.original) ||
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
	if err := e.logs.apply(&cfg, e.original); err != nil {
		return fail(pageStreams, err)
	}
	seen := make(map[string]int)
	for i, r := range e.rules {
		if err := config.ValidateEnvName(r.name); err != nil {
			return fail(pageEnvironment, fmt.Errorf(i18n.Text().GUIRuleInvalid, i+1, err))
		}
		key := config.EnvNameKey(r.name)
		if n := seen[key]; n != 0 {
			return fail(pageEnvironment, fmt.Errorf(i18n.Text().GUIRuleDuplicate, n, i+1))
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
	msg := i18n.Text()
	tabs(c, &e.page, msg.GUIGeneral, msg.GUIRestartAndStop, msg.GUIStreams, msg.GUIEnvironment)
	body := ui.Scroll(c.Key(e.page)).Grow(1).FillWidth().Padding(16).Gap(11)
	if _, h := c.Size(); e.page == pageRestart || e.page == pageStreams || e.page == pageBasic && h < 410 {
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
		ui.Text(c, label).Width(labelWidth(c, 74)).Shrink(0)
		controls()
	})
}

func editorHint(c *ui.Context, text string) {
	ui.Text(c, text).FillWidth().TextColor(c.Theme().TextMuted).FontSize(12)
}

func (e *taskEditor) basic(c *ui.Context, w *mygo.Window) {
	msg := i18n.Text()
	editorField(c, msg.GUITaskName, func() {
		field := ui.TextInput(c, &e.name).Label(msg.GUITaskName).Grow(1).ReadOnly(e.fixedName)
		if e.fixedName {
			field.TextColor(c.Theme().TextMuted).Tooltip(msg.GUIRenameHint)
		} else {
			field.AutoFocus()
		}
	})
	editorField(c, msg.GUIDescription, func() {
		literalArea(c, &e.draft.Description).Label(msg.GUIDescription).Placeholder(msg.GUIOptional).Grow(1).MinHeight(30).Lines(1, 3)
	})
	editorPath(c, w, msg.GUIExecutable, &e.draft.Executable, msg.GUIProgramPath, pickProgram)
	editorPath(c, w, msg.GUIDirectory, &e.draft.WorkingDirectory, msg.GUIDirectoryHint, pickDirectory)
	e.logonDelay.view(c, &e.draft.Autostart)
	e.args.view(c)
}

func (e *taskEditor) streams(c *ui.Context, w *mygo.Window) {
	msg := i18n.Text()
	editorPath(c, w, msg.GUIStdin, &e.draft.Stdin, "NUL", pickFile)
	editorPath(c, w, msg.GUIStdout, &e.draft.Stdout, "NUL", pickFile)
	editorPath(c, w, msg.GUIStderr, &e.draft.Stderr, "NUL", pickFile)
	editorHint(c, msg.GUIStreamHint)
	editorHint(c, msg.GUIAppendHint)
	ui.Divider(c)
	e.logs.view(c, e.original, e.draft)
}

type pathKind int

const (
	pickFile pathKind = iota
	pickProgram
	pickDirectory
)

func editorPath(c *ui.Context, w *mygo.Window, label string, path *string, hint string, kind pathKind) {
	editorField(c, label, func() {
		ui.TextInput(c, path).Label(label).Placeholder(hint).Grow(1).Basis(0)
		if ui.Button(c, i18n.Text().GUIBrowse).Label(fmt.Sprintf(i18n.Text().GUIChoosePath, label)).MinWidth(70).Shrink(0).Clicked() {
			go pickEditorPath(w, label, *path, path, kind)
		}
	})
}

// Native dialogs spin a nested message loop. Start them outside the render
// pass and publish a successful choice back on the editor's UI thread.
func pickEditorPath(w *mygo.Window, label, initial string, dst *string, kind pathKind) {
	msg := i18n.Text()
	opts := mygo.OpenDialogOptions{
		Parent: w, Title: fmt.Sprintf(msg.GUIChoosePath, label), DefaultPath: initial, Directory: kind == pickDirectory,
	}
	if kind == pickProgram {
		opts.Filters = []mygo.FileFilter{
			{Name: msg.GUIExecutables, Extensions: []string{"exe"}},
			{Name: msg.GUIAllFiles, Extensions: []string{"*"}},
		}
	}
	files, err := mygo.Dialog.Open(opts)
	if err != nil {
		reportGUIError("choose-path", err)
		mygo.Dialog.Message(mygo.MessageOptions{Parent: w, Type: mygo.MessageError, Message: fmt.Sprintf(msg.GUIChoosePathFailed, label), Detail: err.Error()})
	} else if len(files) != 0 {
		w.Update(func() { *dst = files[0] })
	}
}

func (e *taskEditor) environment(c *ui.Context) {
	msg := i18n.Text()
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		if ui.Button(c, msg.GUIAddVariable).Clicked() {
			e.rules = append(e.rules, &editorRule{action: "set", reveal: true})
		}
		ui.Text(c, msg.GUIVariableSecurity).Grow(1).TextColor(c.Theme().TextMuted).FontSize(12)
	})
	if len(e.rules) == 0 {
		editorHint(c, msg.GUINoRules)
		return
	}
	remove := -1
	for i, r := range e.rules {
		ui.Column(c.Key(r)).FillWidth().Gap(6).Children(func() {
			ui.Row(c).FillWidth().Gap(7).Children(func() {
				ui.TextInput(c, &r.name).Label(msg.GUIVariableName).Placeholder(msg.GUIVariableName).Grow(1).Basis(0)
				selectOption(c, &r.action, envOptions()...).Label(msg.GUIVariableAction).MinWidth(80).Width(90)
				caption := msg.GUIShowValue
				if r.reveal {
					caption = msg.GUIHideValue
				}
				if ui.Button(c, caption).Disabled(r.action == "unset").MinWidth(76).Shrink(0).Clicked() {
					r.reveal = !r.reveal
				}
				if ui.Button(c, msg.GUIDelete).MinWidth(60).Shrink(0).Clicked() {
					remove = i
				}
			})
			if r.reveal && r.action != "unset" {
				literalArea(c, &r.value).Label(msg.GUIVariableValue).Placeholder(msg.GUIVariableHint).FillWidth().MinHeight(30).Lines(1, 4)
			}
		})
	}
	if remove >= 0 {
		e.rules = slices.Delete(e.rules, remove, remove+1)
	}
	editorHint(c, msg.GUIEnvironmentHint)
}
