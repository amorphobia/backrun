package scheduler

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

const (
	taskCreate       = 2
	taskUpdate       = 4
	interactiveToken = 3
	logonTrigger     = 9
	execAction       = 0
)

type Task struct {
	Name                string
	Command             string
	Config              config.Config
	State               string
	LastRun             string
	LastResult          *uint32
	HasLogon            bool
	DemandStartDisabled bool
	instances           int32
}

func (t Task) Active() bool { return t.instances > 0 || t.State == "Running" || t.State == "Queued" }

func (t Task) RequireStopped() error {
	if t.instances != 0 || (t.State != "Ready" && t.State != "Disabled") {
		return errors.New(i18n.Text().AppStopFirst)
	}
	return nil
}

// CheckAvailable checks for any registration, including tasks not owned by
// Backrun. An access failure must not be mistaken for an available name.
func (s *Store) CheckAvailable(name string) error {
	if err := config.ValidateName(name); err != nil {
		return err
	}
	if s.folder == nil {
		return nil
	}
	var b batch
	defer b.close()
	b.method(s.folder, "GetTask", name)
	if missing(b.err) {
		return nil
	}
	if b.err != nil {
		return fmt.Errorf(i18n.Text().AppTaskExistsCheck, name, b.err)
	}
	return fmt.Errorf(i18n.Text().AppTaskExists, name)
}

func (s *Store) registered(b *batch, name string) *ole.IDispatch {
	if err := config.ValidateName(name); err != nil {
		b.err = err
		return nil
	}
	if s.folder == nil {
		b.err = fmt.Errorf(i18n.Text().AppTaskMissing, name)
		return nil
	}
	reg := b.method(s.folder, "GetTask", name)
	if missing(b.err) {
		b.err = fmt.Errorf(i18n.Text().AppTaskMissingCause, name, b.err)
	}
	return reg
}

func (s *Store) inspect(b *batch, reg *ole.IDispatch) (Task, *ole.IDispatch, error) {
	path := b.text(reg, "Path")
	name := b.text(reg, "Name")
	def := b.object(reg, "Definition")
	doc := b.text(def, "XmlText")
	data := b.text(def, "Data")
	if b.err != nil {
		return Task{}, nil, b.err
	}
	t, err := parseDefinition(path, name, s.sid, doc, data)
	if err != nil {
		return Task{}, nil, fmt.Errorf(i18n.Text().AppTaskKept, name, err)
	}
	state := b.number(reg, "State")
	t.instances = b.number(b.method(reg, "GetInstances", 0), "Count")
	if b.err != nil {
		return Task{}, nil, b.err
	}
	t.State = "Unknown"
	if state >= 1 && state <= 4 {
		t.State = []string{"", "Disabled", "Queued", "Ready", "Running"}[state]
	}
	// LastRunTime is a local OLE DATE. Unavailable history is not a
	// registration error and should not prevent the task being managed.
	var history batch
	defer history.close()
	tm, _ := history.get(reg, "LastRunTime").(time.Time)
	var result batch
	defer result.close()
	n, ok := result.get(reg, "LastTaskResult").(int32)
	t.LastRun, t.LastResult = taskHistory(tm, n, ok)
	return t, def, nil
}

func taskHistory(tm time.Time, result int32, hasResult bool) (string, *uint32) {
	var last string
	if tm.Year() >= 1901 {
		last = tm.Format(time.DateTime)
	}
	// A new task may report a placeholder date. Preserve a real process
	// exit code equal to SCHED_S_TASK_HAS_NOT_RUN when a run is recorded.
	if (last == "" || last == "1999-11-30 00:00:00") && (!hasResult || result == int32(windows.SCHED_S_TASK_HAS_NOT_RUN)) {
		return "", nil
	}
	if !hasResult {
		return last, nil
	}
	code := uint32(result)
	return last, &code
}

func (s *Store) Get(name string) (Task, error) {
	var b batch
	defer b.close()
	t, _, err := s.inspect(&b, s.registered(&b, name))
	return t, err
}

// List separates per-task rejections from errors enumerating the folder.
func (s *Store) List() ([]Task, []error, error) {
	tasks := []Task{}
	var warnings []error
	if s.folder == nil {
		return tasks, nil, nil
	}
	var b batch
	defer b.close()
	collection := b.method(s.folder, "GetTasks", 1) // TASK_ENUM_HIDDEN
	count := b.number(collection, "Count")
	if b.err != nil {
		return nil, nil, b.err
	}
	for i := 1; i <= int(count); i++ {
		var one batch
		t, _, err := s.inspect(&one, one.object(collection, "Item", i))
		one.close()
		if err != nil {
			warnings = append(warnings, err)
			continue
		}
		tasks = append(tasks, t)
	}
	sort.Slice(tasks, func(i, j int) bool { return strings.ToLower(tasks[i].Name) < strings.ToLower(tasks[j].Name) })
	return tasks, warnings, nil
}

func (s *Store) Create(t Task) error {
	if err := config.ValidateName(t.Name); err != nil {
		return err
	}
	if s.folder == nil {
		return errors.New(i18n.Text().AppFolderMissing)
	}
	data, err := config.Encode(t.Config)
	if err != nil {
		return err
	}
	var b batch
	defer b.close()
	def := b.method(s.service, "NewTask", 0)
	info := b.object(def, "RegistrationInfo")
	b.put(info, "Source", "Backrun")
	if t.Config.Description != "" {
		b.put(info, "Description", t.Config.Description)
	}
	p := b.object(def, "Principal")
	b.put(p, "UserId", s.sid)
	b.put(p, "LogonType", interactiveToken)
	b.put(p, "RunLevel", 0)
	settings := b.object(def, "Settings")
	b.put(settings, "MultipleInstances", 2) // TASK_INSTANCES_IGNORE_NEW
	b.put(settings, "DisallowStartIfOnBatteries", false)
	b.put(settings, "StopIfGoingOnBatteries", false)
	b.put(settings, "ExecutionTimeLimit", "PT0S")
	b.put(settings, "AllowDemandStart", true)
	b.put(settings, "AllowHardTerminate", true)
	b.put(settings, "Enabled", true)
	b.put(def, "Data", data)
	t.HasLogon = t.Config.NeedsLogonTrigger()
	if t.HasLogon {
		s.setLogon(&b, def, t.Config)
	}
	exec := b.method(b.object(def, "Actions"), "Create", execAction)
	b.put(exec, "Path", t.Command)
	b.put(exec, "Arguments", actionArgs(t.Name))
	return s.save(&b, def, t, taskCreate)
}

func (s *Store) setLogon(b *batch, def *ole.IDispatch, c config.Config) {
	col := b.object(def, "Triggers")
	exists := b.number(col, "Count") != 0
	if !c.NeedsLogonTrigger() {
		if exists {
			b.call(col, "Remove", 1)
		}
		return
	}
	var tr *ole.IDispatch
	if exists {
		tr = b.object(col, "Item", 1)
	} else {
		tr = b.method(col, "Create", logonTrigger)
		b.put(tr, "UserId", s.sid)
	}
	// A disabled trigger keeps its delay without disabling manual starts.
	b.put(tr, "Enabled", c.Autostart)
	if exists || c.AutostartDelay != 0 {
		b.put(tr, "Delay", "PT"+strings.ToUpper(config.FormatAutostartDelay(c.AutostartDelay)))
	}
}

func (s *Store) save(b *batch, def *ole.IDispatch, t Task, flags int) error {
	if err := s.register(b, def, t, flags); err != nil {
		return err
	}
	return s.verifySaved(t, flags)
}

// Keep registration and verification distinct. A failed TASK_CREATE may mean
// another task owns the name, so a rename must never roll back that failure.
func (s *Store) register(b *batch, def *ole.IDispatch, t Task, flags int) error {
	if b.err != nil {
		return b.err
	}
	b.call(s.folder, "RegisterTaskDefinition", t.Name, def, flags, s.sid, nil, interactiveToken, nil)
	if b.err != nil {
		var ce *comError
		if flags == taskCreate && errors.As(b.err, &ce) && (ce.code == 0x800700b7 || ce.code == 0x80070050) {
			return fmt.Errorf(i18n.Text().AppNameTaken, t.Name, b.err)
		}
		if errors.As(b.err, &ce) && ce.code == 0x800700a1 {
			return fmt.Errorf(i18n.Text().AppNameRejected, b.err)
		}
		return fmt.Errorf(i18n.Text().AppRegisterTask, t.Name, b.err)
	}
	return nil
}

func (s *Store) verifySaved(t Task, flags int) error {
	check, err := s.Get(t.Name)
	if err != nil {
		return fmt.Errorf(i18n.Text().AppReadBack, err)
	}
	if !check.SameDefinition(t) {
		return fmt.Errorf(i18n.Text().AppReadBackMismatch, t.Name)
	}
	// Only a rename carries the original scheduler state into TASK_CREATE.
	if flags == taskCreate && t.State != "" && (check.State != t.State || check.RequireStopped() != nil) {
		return fmt.Errorf(i18n.Text().AppReadBackState, t.Name)
	}
	// CLI, GUI, import and repair all pass through this read-back check.
	// Previews and unchanged configurations never reach this point.
	if flags == taskCreate {
		_ = eventlog.Write(eventlog.TaskCreated, eventlog.Registration(t.Name))
	} else {
		_ = eventlog.Write(eventlog.TaskUpdated, eventlog.Registration(t.Name))
	}
	return nil
}

// SameDefinition compares the saved settings, excluding transient run state and history.
func (a Task) SameDefinition(b Task) bool {
	return a.Name == b.Name && a.Command == b.Command && a.HasLogon == b.HasLogon &&
		a.DemandStartDisabled == b.DemandStartDisabled && sameConfig(a.Config, b.Config)
}

func sameConfig(a, b config.Config) bool {
	// XML omits empty lists and persists calendar intervals by name.
	for _, c := range []*config.Config{&a, &b} {
		if len(c.Arguments) == 0 {
			c.Arguments = nil
		}
		if len(c.Environment) == 0 {
			c.Environment = nil
		}
		if c.LogRotateInterval != "" {
			c.LogRotateInterval = c.RotationInterval()
		}
	}
	return reflect.DeepEqual(a, b)
}

func (s *Store) Update(old, next Task) error {
	return s.update(old, next, false)
}

// Replace requires a stopped task even if the configuration is identical.
func (s *Store) Replace(old, next Task) error {
	return s.update(old, next, true)
}

// Re-read before changing the task, preserving unrelated scheduler properties.
func (s *Store) update(old, next Task, requireStopped bool) error {
	if old.Name != next.Name {
		return errors.New(i18n.Text().AppRenameRequired)
	}
	if err := next.Config.Validate(); err != nil {
		return err
	}
	var b batch
	defer b.close()
	current, def, err := s.inspect(&b, s.registered(&b, old.Name))
	if err != nil {
		return err
	}
	if !current.SameDefinition(old) {
		return errors.New(i18n.Text().AppTaskChanged)
	}
	if requireStopped {
		if err := current.RequireStopped(); err != nil {
			return err
		}
	}
	if old.SameDefinition(next) {
		return nil
	}
	if old.Command != next.Command {
		action := b.object(b.object(def, "Actions"), "Item", 1)
		b.put(action, "Path", next.Command)
	}
	a, c := old.Config, next.Config
	if a.Autostart != c.Autostart || a.AutostartDelay != c.AutostartDelay || old.HasLogon != next.HasLogon {
		s.setLogon(&b, def, c)
	}
	if a.Description != c.Description {
		b.put(b.object(def, "RegistrationInfo"), "Description", c.Description)
	}
	a.Autostart, a.AutostartDelay, a.Description = c.Autostart, c.AutostartDelay, c.Description
	if !sameConfig(a, c) {
		data, err := config.Encode(c)
		if err != nil {
			return err
		}
		b.put(def, "Data", data)
	}
	return s.save(&b, def, next, taskUpdate)
}

func (s *Store) Start(name string) error {
	var b batch
	defer b.close()
	reg := s.registered(&b, name)
	t, _, err := s.inspect(&b, reg)
	if err != nil {
		return err
	}
	if !t.Active() {
		// Run can report success without doing anything when demand start is off.
		if t.DemandStartDisabled {
			return errors.New(i18n.Text().AppDemandStartDisabled)
		}
		b.call(reg, "Run", nil)
	}
	return b.err
}

func (s *Store) Stop(name string) error {
	var b batch
	defer b.close()
	reg := s.registered(&b, name)
	t, _, err := s.inspect(&b, reg)
	if err != nil {
		return err
	}
	if t.Active() {
		b.call(reg, "Stop", 0)
	}
	return b.err
}

func (s *Store) Remove(name string) error {
	return s.remove(name, nil)
}

// RemoveUnchanged prevents a dialog that stayed open while another process
// replaced a task from deleting a definition the user has never seen.
func (s *Store) RemoveUnchanged(original Task) error {
	return s.remove(original.Name, &original)
}

func (s *Store) remove(name string, expected *Task) error {
	var b batch
	defer b.close()
	reg := s.registered(&b, name)
	t, _, err := s.inspect(&b, reg)
	if err != nil {
		return err
	}
	if err := t.RequireStopped(); err != nil {
		return err
	}
	if expected != nil && (!t.SameDefinition(*expected) || (expected.State == "Disabled") != (t.State == "Disabled")) {
		return errors.New(i18n.Text().AppTaskChanged)
	}
	b.call(s.folder, "DeleteTask", t.Name, 0)
	if b.err == nil {
		_ = eventlog.Write(eventlog.TaskDeleted, eventlog.Registration(t.Name))
	}
	return b.err
}
