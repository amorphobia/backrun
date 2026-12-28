package logfile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
)

func TestSelect(t *testing.T) {
	for _, tc := range []struct{ out, err, stream, want, key string }{
		{"", "", "", "", ""},
		{"NUL", `\\.\nul`, "", "", ""},
		{"out", "err", "", "out", "stdout"},
		{"out", "err", "stderr", "err", "stderr"},
		{"both", "both", "", "both", "stdout"},
		{"both", "both", "stderr", "both", "stderr"},
		{"", "err", "", "err", "stderr"},
		{"nul", "err", "stdout", "", ""},
		{"out", "", "stderr", "", ""},
		{"out", "err", "stdin", "", ""},
	} {
		path, key, err := Select(config.Config{Stdout: tc.out, Stderr: tc.err}, tc.stream)
		if path != tc.want || key != tc.key || (err != nil) != (tc.want == "") {
			t.Errorf("%+v: got %q, %q, %v", tc, path, key, err)
		}
	}
}

func TestFileChecks(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{"", "NUL", "text.txt", dir, filepath.Join(dir, "missing"), `\\.\pipe\Backrun-log`, `C:\NUL`} {
		// These paths must be rejected before dispatch to an editor.
		if err := checkFile(path); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
	missing := filepath.Join(dir, "no file.log")
	if err := OpenCLI(missing, true); err == nil {
		t.Fatal("opened a missing log")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "中文 1.err")
	if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkFile(path); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITOR", `"unclosed`)
	if err := OpenCLI(path, false); err == nil || !strings.Contains(err.Error(), "EDITOR") {
		t.Fatalf("invalid editor: %v", err)
	}
}

func TestEditorPriority(t *testing.T) {
	dir := t.TempDir()
	if got := editorFor(false, " ", dir); got != "" {
		t.Fatalf("expected default GUI, got %q", got)
	}
	edit := filepath.Join(dir, "edit.exe")
	if err := os.WriteFile(edit, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got := editorFor(false, "", dir); got != edit {
		t.Fatalf("system editor: %q", got)
	}
	if got := editorFor(false, " code --wait ", dir); got != "code --wait" {
		t.Fatalf("caller preference: %q", got)
	}
	if got := editorFor(true, "code --wait", dir); got != "" {
		t.Fatalf("--gui did not skip both choices: %q", got)
	}
}

func TestEditorArgs(t *testing.T) {
	path := `C:\文件 & %TEMP% (1).log`
	exe := filepath.Join(t.TempDir(), "Editor With Spaces.exe")
	if err := os.WriteFile(exe, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for input, want := range map[string][]string{
		exe:                                   {exe, path},
		`"` + exe + `" --wait "profile 1" ""`: {exe, "--wait", "profile 1", "", path},
	} {
		cmd, err := editorCommand(input, path)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cmd.Args, want) {
			t.Errorf("got %q, want %q", cmd.Args, want)
		}
	}
}

func TestBatchLauncher(t *testing.T) {
	// Emulate a CLI shim which forwards %* to a native editor. Assert the
	// exact argument boundaries instead of relying on the system code page.
	dir := t.TempDir()
	exe := filepath.Join(dir, "fake editor & (1).cmd")
	if err := os.WriteFile(exe, []byte("@echo off\r\nsetlocal\r\necho %*\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{`a b.err`, `log&more.out`, `%TEMP% (stdout) ! ^ &.log`} {
		path := `C:\Logs\` + file
		cmd, err := editorCommand(`"`+exe+`" --wait "two words"`, path)
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != `"--wait" "two words" "`+path+`"` {
			t.Errorf("path %q: %q, %v", path, out, err)
		}
	}
}
