package taskfile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "备份 A.xml")
	if err := Write(file, []byte("original"), false); err != nil {
		t.Fatal(err)
	}
	if err := Write(file, []byte("unwanted"), false); !errors.Is(err, os.ErrExist) {
		t.Fatalf("missing conflict error: %v", err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "original" {
		t.Fatalf("original lost: %q, %v", data, err)
	}
	if err := Write(file, []byte("updated"), true); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "updated" {
		t.Fatalf("replacement failed: %q, %v", data, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected temporary files: %v, %v", entries, err)
	}
}

func TestReadBasesAndErrors(t *testing.T) {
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
		var input io.Reader
		if path == "-" {
			input = strings.NewReader(xml)
		}
		name, c, err := Read(path, input)
		if err != nil || name != "demo" || c.Executable != filepath.Join(base, "demo.exe") {
			t.Fatalf("%s: %q, %+v, %v", path, name, c, err)
		}
	}
	bad := io.MultiReader(strings.NewReader(xml), iotest.ErrReader(io.ErrUnexpectedEOF))
	if _, _, err := Read("-", bad); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("lost read failure after XML: %v", err)
	}
}

func TestReadMissingInput(t *testing.T) {
	if _, _, err := Read("-", nil); err == nil {
		t.Fatal("accepted missing input stream")
	}
}
