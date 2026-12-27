package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
)

func TestTransferOptions(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want Request
	}{
		{[]string{"export", "服务 A", "-"}, Request{Command: "export", Name: "服务 A", File: "-"}},
		{[]string{"export", "demo", "-f", "a b.xml"}, Request{Command: "export", Name: "demo", File: "a b.xml", Force: true}},
		{[]string{"export", "--force", "--", "--help", "-copy"}, Request{Command: "export", Name: "--help", File: "-copy", Force: true}},
		{[]string{"import", "-"}, Request{Command: "import", File: "-"}},
		{[]string{"import", "-", "--name", "副本"}, Request{Command: "import", File: "-", Name: "副本"}},
		{[]string{"import", "-r", "-n=-test", "--", "-x"}, Request{Command: "import", Name: "-test", File: "-x", Replace: true}},
		{[]string{"import", "-d", "a.xml", "--name=A=B", "--replace"}, Request{Command: "import", Name: "A=B", File: "a.xml", DryRun: true, Replace: true}},
		{[]string{"export", "x", "--help"}, Request{Command: "export", Help: true}},
		{[]string{"import", "-", "-h"}, Request{Command: "import", Help: true}},
	} {
		got, err := Parse(tc.args)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %+v, %v, want %+v", tc.args, got, err, tc.want)
		}
	}
	for _, args := range [][]string{
		{"export"}, {"export", "demo"}, {"export", "demo", ""}, {"export", "demo", "x", "y"},
		{"export", "../demo", "-"}, {"export", "demo", "x", "-f", "--force"},
		{"export", "-r", "x", "y"}, {"export", "--force=false", "x", "y"},
		{"import"}, {"import", ""}, {"import", "x", "y"}, {"import", "--name"}, {"import", "x", "-n", "-r"},
		{"import", "x", "--name="}, {"import", "x", "-n", "a/b"}, {"import", "x", "-n", "y", "--name=z"},
		{"import", "-d", "-", "--dry-run"}, {"import", "-", "-f"}, {"import", "-", "-r="},
	} {
		if _, err := Parse(args); err == nil {
			t.Errorf("unexpectedly accepted %q", args)
		}
	}
}

func TestSaveExport(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "备份 A.xml")
	if err := saveExport(file, []byte("original"), false); err != nil {
		t.Fatal(err)
	}
	if err := saveExport(file, []byte("unwanted"), false); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("missing conflict error: %v", err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "original" {
		t.Fatalf("original lost: %q, %v", data, err)
	}
	if err := saveExport(file, []byte("updated"), true); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "updated" {
		t.Fatalf("replacement failed: %q, %v", data, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected temporary files: %v, %v", entries, err)
	}
}

func TestImportBasesAndReadErrors(t *testing.T) {
	const xml = `<BackrunTask xmlns="urn:backrun:export" version="1"><Name>demo</Name><Process><Executable>.\demo.exe</Executable></Process></BackrunTask>`
	dir := t.TempDir()
	file := filepath.Join(dir, "demo.xml")
	if err := os.WriteFile(file, []byte(xml), 0600); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for path, base := range map[string]string{file: dir, "-": cwd} {
		var input io.Reader = iotest.ErrReader(io.ErrUnexpectedEOF)
		if path == "-" {
			input = strings.NewReader(xml)
		}
		name, c, err := readImport(path, input)
		if err != nil || name != "demo" || c.Executable != filepath.Join(base, "demo.exe") {
			t.Fatalf("%s: %q, %+v, %v", path, name, c, err)
		}
	}
	bad := io.MultiReader(strings.NewReader(xml), iotest.ErrReader(io.ErrUnexpectedEOF))
	if _, _, err := readImport("-", bad); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("lost read failure after XML: %v", err)
	}
}

func TestTransferOutput(t *testing.T) {
	task := scheduler.Task{Name: "Demo", Command: `C:\backrun.exe`, Config: config.Config{
		Executable: `C:\app.exe`, Arguments: []string{"private-arg", ""},
		Environment: []config.EnvVar{{Name: "MODE", Value: "private-env"}},
	}}
	var out bytes.Buffer
	if err := previewImport(&out, task, "新建"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "private") || !strings.Contains(out.String(), "MODE") || !strings.Contains(out.String(), task.Config.Executable) {
		t.Fatalf("bad preview: %q", out.String())
	}
	out.Reset()
	r := Request{File: "-"}
	if err := exportTask(r, task, &out); err != nil {
		t.Fatal(err)
	}
	name, got, err := readImport("-", &out)
	if err != nil || name != task.Name || !reflect.DeepEqual(got, task.Config) {
		t.Fatalf("unusable stdout: %q, %+v, %v", name, got, err)
	}
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	if err := exportTask(r, task, writer); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("lost write failure: %v", err)
	}
}
