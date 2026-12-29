package cli

import (
	"bytes"
	"strings"
	"testing"
	"unicode"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/scheduler"
)

func TestEnglishHelpAndParsing(t *testing.T) {
	chinese := HelpFor("")
	i18n.Set("en-US")
	defer i18n.Set("zh-CN")

	root := HelpFor("")
	for _, part := range []string{"Usage", "Commands", "-L, --lang <language>", "BACKRUN_LANG", "zh-Hans", "backrun -L en help"} {
		if !strings.Contains(root, part) {
			t.Errorf("missing %q in global help", part)
		}
	}
	for _, c := range commands() {
		help := HelpFor(c.name)
		if !strings.Contains(help, "Usage\n  backrun "+c.name) || !strings.Contains(help, "Show help and exit") ||
			strings.ContainsFunc(help, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Errorf("incomplete translation for %s:\n%s", c.name, help)
		}
	}
	if _, err := Parse([]string{"stop", "demo", "--lang", "en"}); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Errorf("unexpected option error: %v", err)
	}
	if _, err := Parse([]string{"restart", "demo", "-f", "--force"}); err == nil || !strings.Contains(err.Error(), "--force was specified more than once") {
		t.Errorf("unexpected duplicate option error: %v", err)
	}
	i18n.Set("zh-CN")
	if chinese == root || HelpFor("") != chinese {
		t.Error("help did not follow the language selection")
	}
}

func TestEnglishTaskOutput(t *testing.T) {
	task := scheduler.Task{Name: "demo", State: "Ready", Config: config.Config{
		Executable: "D:\\worker.exe", Arguments: []string{"--lang", "zh-CN"},
		StopMethod: "force", Environment: []config.EnvVar{
			{Name: "MODE", Value: "中文"}, {Name: "HIDDEN", Unset: true},
		},
	}}
	machineOutput := func() string {
		var out bytes.Buffer
		for _, err := range []error{
			info(&out, task, true), status(&out, task, true), list(&out, []scheduler.Task{task}, true),
			get(&out, task.Config, ""), get(&out, task.Config, "arguments"),
			exportTask(Request{File: "-"}, task, &out),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
		return out.String()
	}
	want := machineOutput()
	i18n.Set("en-US")
	defer i18n.Set("zh-CN")
	if got := machineOutput(); got != want || !strings.Contains(got, "中文") {
		t.Fatalf("language affected machine-readable output:\n%s", got)
	}
	var out bytes.Buffer
	if err := info(&out, task, false); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"Task name", "Stop timeout", "10s (unused with force)", "--lang zh-CN", "set MODE=中文", "unset HIDDEN"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("missing %q in task details:\n%s", part, out.String())
		}
	}
	out.Reset()
	if err := previewImport(&out, task, i18n.Text().CLICreate); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Create task (no changes saved)") || strings.Contains(out.String(), "中文") || strings.Contains(out.String(), "--lang") {
		t.Errorf("unexpected preview:\n%s", out.String())
	}
}
