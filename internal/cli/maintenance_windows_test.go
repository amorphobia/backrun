package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/version"
)

func TestVersionWithoutScheduler(t *testing.T) {
	var first string
	for _, arg := range []string{"version", "-v", "--version"} {
		r, err := Parse([]string{arg})
		if err != nil {
			t.Fatal(err)
		}
		var out, diag bytes.Buffer
		if err := Execute(r, nil, &out, &diag); err != nil || diag.Len() != 0 {
			t.Fatalf("%s: %v, %s", arg, err, diag.String())
		}
		for _, s := range []string{"Backrun " + version.Number, "Git", runtime.GOOS + "/" + runtime.GOARCH, runtime.Version()} {
			if !strings.Contains(out.String(), s) {
				t.Fatalf("missing %q in %q", s, out.String())
			}
		}
		if arg == "version" {
			first = out.String()
		} else if out.String() != first {
			t.Fatalf("%s output differs from version", arg)
		}
	}
	if !strings.Contains(HelpFor(""), "-v, --version") {
		t.Fatal("missing version in global help")
	}
}

func TestCheckOutput(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "other.exe")
	if err := os.WriteFile(other, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	task := scheduler.Task{
		Name: "demo", Command: other, State: "Ready",
		Config: config.Config{
			Executable: other, Arguments: []string{"sensitive-arg"},
			Environment: []config.EnvVar{{Name: "MODE", Value: "sensitive-value"}},
		},
	}
	var out bytes.Buffer
	if err := check(&out, task, false); err != nil || !strings.Contains(out.String(), "0 个错误，1 个警告") {
		t.Fatalf("expected successful check with a warning: %q, %v", out.String(), err)
	}
	task.Config.Executable = filepath.Join(dir, "absent.exe")
	task.Config.Stderr = filepath.Join(dir, "absent", "log.txt")
	for _, asJSON := range []bool{true, false} {
		out.Reset()
		err := check(&out, task, asJSON)
		if err == nil || strings.Contains(out.String()+err.Error(), "sensitive") {
			t.Fatalf("expected a failure without private data: %q, %v", out.String(), err)
		}
		if asJSON {
			var report checkReport
			if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Name != task.Name ||
				report.Errors != 2 || report.Warnings != 1 || len(report.Checks) != 7 {
				t.Fatalf("expected complete JSON on failure: %q, %v", out.String(), err)
			}
		} else if !strings.Contains(out.String(), "[错误]  目标程序") || !strings.Contains(out.String(), "2 个错误，1 个警告") {
			t.Fatalf("incomplete text report: %q", out.String())
		}
	}
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	for _, asJSON := range []bool{false, true} {
		if err := check(writer, task, asJSON); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("lost write failure: %v", err)
		}
	}
}
