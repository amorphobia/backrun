package supervisor

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"golang.org/x/sys/windows"
)

func TestEnvironmentBlock(t *testing.T) {
	if block, err := taskEnvironment(nil); err != nil || block != nil {
		t.Fatal("no rules should preserve native inheritance")
	}
	base := []string{"z=1", "Path=old", "ABC=old", "=C:=C:\\App", "A=1", "a=2", "AB=3", "EMPTY=old"}
	rules := []config.EnvVar{
		{Name: "path", Value: "路径 = 𠮷"},
		{Name: "Abc", Unset: true},
		{Name: "empty"},
	}
	block, err := environmentBlock(base, rules)
	want := "=C:=C:\\App\x00a=2\x00AB=3\x00empty=\x00path=路径 = 𠮷\x00z=1\x00\x00"
	if err != nil || !slices.Equal(block, utf16.Encode([]rune(want))) {
		t.Fatalf("unexpected UTF-16 environment block: %v, %v", block, err)
	}
	block, err = environmentBlock([]string{"ABC=old"}, []config.EnvVar{{Name: "abc", Unset: true}})
	if err != nil || !slices.Equal(block, []uint16{0, 0}) {
		t.Fatal("empty environment must end with two NULs")
	}
}

func TestChildEnvironment(t *testing.T) {
	t.Setenv("BACKRUN_TEST_KEEP", "原值")
	t.Setenv("BACKRUN_TEST_OVERRIDE", "before")
	t.Setenv("BACKRUN_TEST_WITH_REF", "%BACKRUN_TEST_KEEP%")
	t.Setenv("BACKRUN_TEST_EMPTY", "before")
	t.Setenv("BACKRUN_TEST_HIDE", "before")
	dir := t.TempDir()
	c := helper(t, dir, "environment", "BACKRUN_TEST_KEEP", "BACKRUN_TEST_OVERRIDE", "BACKRUN_TEST_EXPANDED",
		"BACKRUN_TEST_EMPTY", "BACKRUN_TEST_HIDE")
	c.Stdout = filepath.Join(dir, "env.json")
	c.Environment = []config.EnvVar{
		{Name: "backrun_test_override", Value: "%BACKRUN_TEST_KEEP%=字面值"},
		{Name: "BACKRUN_TEST_EMPTY"},
		{Name: "backrun_test_hide", Unset: true},
		{Name: "BACKRUN_TEST_EXPANDED", Expand: true,
			Value: "%backrun_test_override%/%BACKRUN_TEST_WITH_REF%/%BACKRUN_TEST_MISSING_79BA%"},
	}
	once(t, c, 0)
	var got map[string]string
	if err := json.Unmarshal([]byte(read(t, c.Stdout)), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"BACKRUN_TEST_KEEP":     "原值",
		"BACKRUN_TEST_OVERRIDE": "%BACKRUN_TEST_KEEP%=字面值",
		"BACKRUN_TEST_EMPTY":    "",
		"BACKRUN_TEST_EXPANDED": "before/%BACKRUN_TEST_KEEP%/%BACKRUN_TEST_MISSING_79BA%",
	}
	if !maps.Equal(got, want) {
		t.Fatal("child environment lost an inherited value, expanded incorrectly or confused empty with unset")
	}
	for _, key := range []string{"BACKRUN_TEST_OVERRIDE", "BACKRUN_TEST_EMPTY", "BACKRUN_TEST_HIDE"} {
		if os.Getenv(key) != "before" {
			t.Fatalf("supervisor variable %s was changed", key)
		}
	}
}

func TestEnvironmentRetrySnapshot(t *testing.T) {
	t.Setenv("BACKRUN_TEST_ATTEMPT", "old")
	c := helper(t, t.TempDir(), "retry", "environment")
	c.Stdout = filepath.Join(c.Directory(), "attempts")
	c.Restart, c.RestartDelay = "on-failure", "1ms"
	c.Environment = []config.EnvVar{{Name: "BACKRUN_TEST_ATTEMPT", Value: "prefix;%BACKRUN_TEST_ATTEMPT%", Expand: true}}
	code := run(c, discardEvents(), nil, func(windows.Handle) (func(), error) {
		return nil, os.Setenv("BACKRUN_TEST_ATTEMPT", "new")
	})
	if code != 0 || read(t, c.Stdout) != "prefix;oldprefix;old" {
		t.Fatal("automatic restart did not reuse the original environment block")
	}
}

func TestEnvironmentErrorRedacted(t *testing.T) {
	var msg string
	log := &events{write: func(id uint32, text eventlog.Message) error { msg = text.Text(id); return windows.ERROR_ACCESS_DENIED }}
	c := helper(t, t.TempDir(), "mark")
	c.Environment = []config.EnvVar{{Name: "BACKRUN_TEST_BAD", Value: "sensitive\x00value"}}
	code := run(c, log, nil, allowRetry)
	if code != failureBase|eventlog.Config || msg == "" || strings.Contains(msg, "sensitive") {
		t.Fatal("invalid environment leaked details or did not fail as a configuration error")
	}
}
