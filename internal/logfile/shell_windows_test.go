package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestDefaultEditorCommand(t *testing.T) {
	const exe = `C:\Program Files\Sublime Text\sublime_text.exe`
	for _, tt := range []struct {
		command string
		direct  bool
	}{
		{`"` + exe + `" "%1"`, true},
		{`"` + exe + `" %L`, true},
		{`"` + exe + `" --extra "%1"`, false},
		{`"` + exe + `" "%1" & other`, false},
		{`other.exe "%1"`, false},
		{"", false},
	} {
		if plainEditor(exe, tt.command) != tt.direct {
			t.Errorf("unexpected activation for %q", tt.command)
		}
	}
	if got := (Application{id: "Example_123!App"}).IconPath(); got != `shell:AppsFolder\Example_123!App` {
		t.Errorf("packaged icon path %q", got)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "日志.err")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	app := Application{Name: "不可用的编辑器", id: filepath.Join(dir, "missing.exe"), direct: true}
	if err := app.Open(0, path); err == nil || !strings.Contains(err.Error(), app.Name) {
		t.Fatalf("missing editor should report the original error: %v", err)
	}
}

// Query the real Shell without launching or changing any installed editor.
// Windows Server may have no registered application for a given extension.
func TestShellAssociations(t *testing.T) {
	editor, err := DefaultApplication()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Default editor: %s, direct launch: %t", editor.Name, editor.direct)
	if editor.Name == "" || (editor.direct && !filepath.IsAbs(editor.IconPath())) {
		t.Fatalf("invalid default application: %+v", editor)
	}

	for _, path := range []string{"file.log", "file.err", "file"} {
		apps, err := Applications(path)
		if err != nil {
			t.Logf("%s: %v", path, err)
			continue
		}
		ids := map[string]bool{}
		var names []string
		for _, app := range apps {
			id := strings.ToLower(app.id)
			if app.Name == "" || id == "" || ids[id] {
				t.Errorf("invalid handler: %+v", app)
			}
			ids[id] = true
			names = append(names, app.Name)
		}
		t.Logf("%s: %v", path, names)
	}
}

func TestShellDataObject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "日志 (1) & 2.log")
	if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	// Exercise the actual IShellItem binding and capture the resulting
	// IDataObject at the IAssocHandler::Invoke boundary.
	var called bool
	handler := shellObject{vtable: new([10]uintptr)}
	handler.vtable[8] = syscall.NewCallback(func(_ uintptr, data uintptr) uintptr {
		called = data != 0
		return 0
	})
	if err := withShell(func() error { return invoke(&handler, path) }); err != nil || !called {
		t.Fatalf("invoke: called=%v, err=%v", called, err)
	}
	if unsafe.Sizeof(uintptr(0)) == 8 && unsafe.Sizeof(shellExecuteInfo{}) != 112 {
		t.Fatalf("incorrect SHELLEXECUTEINFO size: %d", unsafe.Sizeof(shellExecuteInfo{}))
	}
}
