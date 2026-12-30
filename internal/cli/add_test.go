package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
)

func TestAddCoversSettings(t *testing.T) {
	cmd := findCommand("add")
	help := HelpFor("add")
	for _, s := range (config.Config{}).Settings() {
		opt, err := cmd.findOption("--" + s.Key)
		if err != nil || !strings.Contains(help, opt.short+", "+opt.long) {
			t.Errorf("missing add option or help for %s", s.Key)
		}
	}
}

func TestAddOptionPositions(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	const name, exe = "本地 服务", "worker.exe"
	params := []string{"-a", "-D", "17s", "--restart=never", "--restart-limit", "0", "-m", "-s", "-d", "--stop-method", "force", "-T", "--help", "--", "", "a b", "x\"y"}
	want := config.Config{
		Executable: filepath.Join(cwd, exe), Arguments: params,
		Description: "服务 A=B", Autostart: true, AutostartDelay: 90 * time.Second, WorkingDirectory: filepath.Join(cwd, "工作 目录"),
		Stdin: filepath.Join(cwd, "in"), Stdout: filepath.Join(cwd, "out"), Stderr: filepath.Join(cwd, "err"),
		Restart: "on-failure", RestartDelay: "500ms", RestartMaxDelay: "2s", RestartLimit: "3", RestartResetAfter: "30s",
		StopMethod: "ctrl-c", StopTimeout: "1m30s",
	}
	long := []string{"--description", "服务 A=B", "--autostart", "--autostart-delay", "1m30s", "--working-directory", "工作 目录",
		"--stdin", "in", "--stdout", "out", "--stderr", "err", "--restart", "on-failure", "--restart-delay", "500ms",
		"--restart-max-delay", "2s", "--restart-limit", "3", "--restart-reset-after", "30s",
		"--stop-method", "ctrl-c", "--stop-timeout", "1m30s"}
	short := []string{"-d", "服务 A=B", "-D", "90s", "-a", "-w", "工作 目录", "-i", "in", "-o", "out", "-e", "err",
		"-r", "on-failure", "-m", "2s", "-n", "3", "-s", "30s", "-t", "500ms", "-T", "1m30s", "-S", "ctrl-c"}
	for _, args := range [][]string{
		slices.Concat([]string{name, exe}, long),
		slices.Concat(short, []string{name, exe}),
		slices.Concat([]string{name}, long, []string{exe}),
		{"--autostart=true", "-m=2s", name, "--description=服务 A=B", "-w", "工作 目录", "--restart-limit=3", exe, "-D=1m30s",
			"--stdin=in", "-o", "out", "--stderr=err", "--restart=on-failure", "-t", "500ms", "-s=30s", "-S=ctrl-c", "--stop-timeout=1m30s"},
	} {
		input := slices.Concat([]string{"add"}, args, []string{"--"}, params)
		got, err := Parse(input)
		if err != nil || got.Command != "add" || got.Help || got.Name != name || !reflect.DeepEqual(got.Config, want) {
			t.Errorf("Parse(%q) = %+v, %v, want configuration %+v", input, got, err, want)
		}
	}
}

func TestAddAutostartDelayOnly(t *testing.T) {
	for _, args := range [][]string{
		{"demo", "app.exe", "--autostart-delay=10s"},
		{"-D", "10s", "demo", "app.exe", "--autostart=false"},
	} {
		r, err := Parse(append([]string{"add"}, args...))
		if err != nil || r.Config.Autostart || r.Config.AutostartDelay != 10*time.Second {
			t.Fatalf("saved delay changed autostart: %+v, %v", r, err)
		}
	}
}

func TestAddLogOptions(t *testing.T) {
	long := []string{"--stdout=worker.log", "--log-timestamp", "stdout", "--log-rotate", "online",
		"--log-rotate-size", "0", "--log-rotate-interval", "daily", "--log-rotate-keep=5"}
	for _, args := range [][]string{
		slices.Concat([]string{"demo", "app.exe"}, long),
		slices.Concat(long, []string{"demo", "app.exe"}),
		slices.Concat([]string{"demo"}, long, []string{"app.exe"}),
		{"-b", "0", "demo", "-p=stdout", "-R", "online", "app.exe", "-k", "5", "-o", "worker.log", "-I", "1d"},
	} {
		input := slices.Concat([]string{"add"}, args, []string{"--", "--log-rotate=off"})
		r, err := Parse(input)
		c := r.Config
		if err != nil || c.LogTimestamp != "stdout" || c.LogRotate != "online" || c.LogRotateSize != "0" ||
			c.LogRotateInterval != "daily" || c.LogRotateKeep != "5" || !slices.Equal(c.Arguments, []string{"--log-rotate=off"}) {
			t.Errorf("Parse(%q) = %+v, %v", input, r, err)
		}
	}
}

func TestAddOptionBoundaries(t *testing.T) {
	for _, args := range [][]string{{"add", "demo", "-h"}, {"add", "demo", "app.exe", "-a", "--help"}} {
		if r, err := Parse(args); err != nil || !r.Help || r.Command != "add" {
			t.Errorf("expected add help for %q, got %+v, %v", args, r, err)
		}
	}
	r, err := Parse([]string{"add", "--", "-h", "app.exe", "--", "-a"})
	if err != nil || r.Help || r.Name != "-h" || r.Config.Autostart || !slices.Equal(r.Config.Arguments, []string{"-a"}) {
		t.Errorf("escaped name and target args: %+v, %v", r, err)
	}
	r, err = Parse([]string{"add", "--", "-worker", "app.exe", "-a", "--", "--help"})
	if err != nil || r.Help || r.Name != "-worker" || !r.Config.Autostart || !slices.Equal(r.Config.Arguments, []string{"--help"}) {
		t.Errorf("options after an escaped name: %+v, %v", r, err)
	}
	r, err = Parse([]string{"add", "-a", "false", "app.exe"})
	if err != nil || !r.Config.Autostart || r.Name != "false" {
		t.Errorf("autostart consumed the name: %+v, %v", r, err)
	}
	r, err = Parse([]string{"add", "demo", "app.exe", "--autostart=false", "--description=--help"})
	if err != nil || r.Help || r.Config.Autostart || r.Config.Description != "--help" {
		t.Errorf("explicit option values: %+v, %v", r, err)
	}
}

func TestAddInvalidOptions(t *testing.T) {
	for _, args := range [][]string{
		{"-a", "demo", "app.exe", "--autostart=false"},
		{"-D", "30s", "demo", "app.exe", "--autostart-delay=2m"},
		{"demo", "app.exe", "-D"}, {"demo", "app.exe", "--autostart-delay="},
		{"demo", "app.exe", "-D=-1s"}, {"demo", "app.exe", "--autostart-delay", "500ms"},
		{"demo", "-r", "always", "app.exe", "--restart=always"},
		{"demo", "app.exe", "-d", "", "-d", "again"},
		{"demo", "--unknown", "app.exe"}, {"demo", "app.exe", "-j"},
		{"demo", "app.exe", "--description", "--"}, {"demo", "app.exe", "-o"}, {"-d", "-a", "demo", "app.exe"},
		{"demo", "app.exe", "--stdin="}, {"demo", "app.exe", "--autostart=yes"},
		{"demo", "app.exe", "-o", "out.log", "-e", "OUT.log", "-p", "stdout"},
		{"demo", "app.exe", "--log-rotate-size=0", "-R", "online"},
		{"demo", "app.exe", "-R", "startup", "--log-rotate=online"},
		{"demo", "app.exe", "--log-timestamp=true"}, {"demo", "app.exe", "-I", "12h"},
		{"demo", "app.exe", "--log-rotate-size=1.5MiB"}, {"demo", "app.exe", "-k=-1"},
		{"demo", "app.exe", "-r", "invalid"}, {"demo", "app.exe", "-t", "0s"},
		{"demo", "app.exe", "-m", "4s"}, {"demo", "app.exe", "-m", "2s", "-t", "3s"},
		{"demo", "app.exe", "-n=-1"}, {"demo", "app.exe", "-s", "0s"},
		{"demo", "-n", "1", "app.exe", "--restart-limit=2"},
		{"demo", "-S", "auto", "app.exe", "--stop-method=force"},
		{"demo", "app.exe", "-T=3s", "--stop-timeout", "5s"},
		{"demo", "app.exe", "--stop-method=wm-quit"}, {"demo", "app.exe", "-S"},
		{"demo", "app.exe", "-T=0s"}, {"demo", "app.exe", "--stop-timeout="},
		{"demo", "app.exe", "-a", "target-arg"}, {"demo", "-a", "--", "app.exe"},
	} {
		if _, err := Parse(append([]string{"add"}, args...)); err == nil {
			t.Errorf("accepted invalid add arguments %q", args)
		}
	}
}
