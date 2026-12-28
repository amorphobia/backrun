package desktop

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/instance"
	"github.com/amorphobia/backrun/internal/logfile"
	"github.com/egoist/mygo/ui"
)

func TestOutputActions(t *testing.T) {
	for _, modern := range []bool{true, false} {
		m := newManager()
		m.setTasks(exampleTasks(), "")
		m.page = detailProcess
		path := m.current().Config.Stdout
		var requested []*outputApps
		var opened []string
		var defaults int
		editor := outputApp{Application: logfile.Application{Name: "示例编辑器"}}
		m.outputs.lookup = func(file string, apps *outputApps) {
			if file == "" {
				defaults++
				*apps = outputApps{list: []outputApp{editor}}
				return
			}
			if file != path {
				t.Fatalf("lookup of unexpected file %q", file)
			}
			requested = append(requested, apps)
		}
		m.outputs.open = func(file string, op outputOp) {
			if op == nil {
				t.Fatal("missing open action")
			}
			opened = append(opened, file)
		}
		tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, modern); m.content(c) }, 840, 550)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("click %s: %v (%v)", label, err, tt.Texts())
			}
		}
		choose := func(label string) {
			t.Helper()
			if err := tt.ChooseMenuItem(label); err != nil {
				t.Fatalf("choose %s: %v (%v)", label, err, tt.Menu())
			}
		}
		open, ok := tt.Find("打开标准输出")
		if !ok {
			t.Fatal("missing open button")
		}
		tt.Move(open.X+open.W/2, open.Y+open.H/2)
		tt.Advance(time.Second)
		if !tt.HasText("使用 示例编辑器 打开") {
			t.Fatal("missing default editor tooltip", tt.Texts())
		}
		click("打开标准输出")
		click("打开标准错误")
		click("标准错误打开方式")
		if !slices.Equal(opened, []string{path}) || len(requested) != 0 || tt.Menu() != nil {
			t.Fatalf("disabled actions or eager lookup: %v %v %v", opened, requested, tt.Menu())
		}
		click("标准输出打开方式")
		tt.Frame()
		if len(requested) != 1 || !slices.Contains(tt.Menu(), "正在查找应用…") {
			t.Fatalf("unexpected menu %v, lookups %d", tt.Menu(), len(requested))
		}
		tt.CloseMenu()
		click("标准输出打开方式")
		*requested[0] = outputApps{list: []outputApp{editor, editor}}
		tt.Frame()
		choose("示例编辑器")
		click("标准输出打开方式")
		choose("打开所在文件夹")
		click("标准输出打开方式")
		if defaults != 1 || len(requested) != 1 || !slices.Contains(tt.Menu(), editor.Name) {
			t.Fatalf("default lookups %d, menu lookups %d, menu %v", defaults, len(requested), tt.Menu())
		}
		choose("选择其他应用…")
		click("标准输出打开方式")
		choose("复制文件路径")
		if !slices.Equal(opened, []string{path, path, path, path}) || tt.Clipboard() != path {
			t.Fatalf("opened %v, copied %q", opened, tt.Clipboard())
		}
	}
}

func TestOutputCache(t *testing.T) {
	m := newManager()
	tasks := exampleTasks()
	tasks[0].Config.Stderr = `C:\Logs\other.LOG`
	tasks[1].Config.Stdout = `D:\Archive\archive.Log`
	m.setTasks(tasks, "")
	m.page = detailProcess
	var requests []*outputApps
	m.outputs.lookup = func(path string, result *outputApps) {
		if path != "" {
			requests = append(requests, result)
		}
	}
	tt := ui.NewTester(func(c *ui.Context) { m.content(c) }, 840, 540)
	open := func(label string, count int) {
		t.Helper()
		if err := tt.Click(label + "打开方式"); err != nil {
			t.Fatal(err)
		}
		if len(requests) != count {
			t.Fatalf("expected %d menu lookups, got %d", count, len(requests))
		}
	}
	open("标准输出", 1)
	tt.CloseMenu()
	open("标准错误", 1)
	*requests[0] = outputApps{err: errors.New("association unavailable")}
	tt.Frame()
	if !slices.Contains(tt.Menu(), "无法读取推荐应用") || len(requests) != 1 {
		t.Fatal(tt.Menu(), len(requests))
	}
	tt.CloseMenu()
	open("标准输出", 2)
	*requests[1] = outputApps{list: []outputApp{{Application: logfile.Application{Name: "文件编辑器"}}}}
	tt.CloseMenu()
	m.setTasks(tasks, tasks[1].Name)
	m.page = detailProcess
	tt.Frame()
	open("标准输出", 2)
	if !slices.Contains(tt.Menu(), "文件编辑器") {
		t.Fatal(tt.Menu())
	}
	if err := tt.ChooseMenuItem("复制文件路径"); err != nil || tt.Clipboard() != tasks[1].Config.Stdout {
		t.Fatalf("cached application list retained another task's path: %q, %v", tt.Clipboard(), err)
	}
	if m.outputs.request("demo.err") == requests[1] || m.outputs.request("no-extension") != m.outputs.request("foo.TXT") {
		t.Fatal("wrong association cache key")
	}
	m.refreshing = true // no scheduler access in the offline test
	m.perform("refresh", m.current())
	tt.Frame()
	open("标准输出", 5)
	if !slices.Contains(tt.Menu(), "正在查找应用…") {
		t.Fatal("manual refresh retained stale apps", tt.Menu())
	}
}

func TestOutputPending(t *testing.T) {
	m := newManager()
	tasks := exampleTasks()
	tasks[0].Config.Stderr = `D:\新目录\error file.err`
	m.setTasks(tasks, "")
	m.page = detailProcess
	d := &instance.Details{ConfigState: instance.ConfigPending, ChangedKeys: []string{"stderr"}}
	m.instances = map[string]*instance.Details{m.current().Name: d}
	var opened string
	m.outputs.open = func(path string, _ outputOp) { opened = path }
	tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, false); m.content(c) }, 704, 480)
	if text := strings.Join(tt.Texts(), " "); !strings.Contains(text, "标准错误路径待重启生效") || strings.Contains(text, "标准输出路径待重启生效") {
		t.Fatal(text)
	}
	if err := tt.Click("打开标准错误"); err != nil || opened != tasks[0].Config.Stderr {
		t.Fatalf("opened %q, %v", opened, err)
	}
	d.ChangedKeys = []string{"env"}
	tt.Frame()
	if tt.HasText("路径待重启生效") {
		t.Fatal(tt.Texts())
	}
}

func TestLongOutputMenu(t *testing.T) {
	m := newManager()
	m.setTasks(exampleTasks(), "")
	m.page = detailProcess
	m.outputs.lookup = func(path string, apps *outputApps) {
		if path == "" {
			return
		}
		apps.loading = false
		for i := range 30 {
			apps.list = append(apps.list, outputApp{Application: logfile.Application{Name: fmt.Sprintf("编辑器 %d", i)}})
		}
	}
	tt := ui.NewTester(func(c *ui.Context) { applyTheme(c, true); m.content(c) }, 704, 380)
	tt.Scroll(450, 200, 0, 220)
	if err := tt.Click("标准输出打开方式"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if tt.Clipboard() != m.current().Config.Stdout {
		t.Fatal("could not reach copy command in a long menu", tt.Menu())
	}
}
