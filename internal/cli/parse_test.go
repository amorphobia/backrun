package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/resultcode"
	"github.com/amorphobia/backrun/internal/scheduler"
)

func TestParseCommands(t *testing.T) {
	const name = "测试 服务"
	for _, tc := range []struct {
		args []string
		want Request
	}{
		{nil, Request{}},
		{[]string{}, Request{}},
		{[]string{"--help"}, Request{Help: true}},
		{[]string{"-h"}, Request{Help: true}},
		{[]string{"help"}, Request{Help: true}},
		{[]string{"version"}, Request{Command: "version"}},
		{[]string{"--version"}, Request{Command: "version"}},
		{[]string{"-v"}, Request{Command: "version"}},
		{[]string{"check", name}, Request{Command: "check", Name: name}},
		{[]string{"events"}, Request{Command: "events"}},
		{[]string{"events", name}, Request{Command: "events", Name: name}},
		{[]string{"events", "-n", "0", "-j"}, Request{Command: "events", JSON: true}},
		{[]string{"events", name, "--limit=3"}, Request{Command: "events", Name: name, Limit: 3}},
		{[]string{"events", "-n", "7", name, "--json"}, Request{Command: "events", Name: name, JSON: true, Limit: 7}},
		{[]string{"events", "-j", "--", "--limit"}, Request{Command: "events", Name: "--limit", JSON: true}},
		{[]string{"events", "-s", "-r", "-n", "5", "-j"}, Request{Command: "events", System: true, Reverse: true, Limit: 5, JSON: true}},
		{[]string{"events", "--system", "--limit=2"}, Request{Command: "events", System: true, Limit: 2}},
		{[]string{"events", name, "--reverse"}, Request{Command: "events", Name: name, Reverse: true}},
		{[]string{"events", "-r", "--", "--system"}, Request{Command: "events", Name: "--system", Reverse: true}},
		{[]string{"log", name}, Request{Command: "log", Name: name}},
		{[]string{"log", "-o", name, "--gui"}, Request{Command: "log", Name: name, Stream: "stdout", GUI: true}},
		{[]string{"log", name, "-g", "--stderr"}, Request{Command: "log", Name: name, Stream: "stderr", GUI: true}},
		{[]string{"log", "--stdout", "--", "--stderr"}, Request{Command: "log", Name: "--stderr", Stream: "stdout"}},
		{[]string{"log", "-g", "-e", "--", "-worker"}, Request{Command: "log", Name: "-worker", Stream: "stderr", GUI: true}},
		{[]string{"repair"}, Request{Command: "repair"}},
		{[]string{"repair", "-d"}, Request{Command: "repair", DryRun: true}},
		{[]string{"repair", name}, Request{Command: "repair", Name: name}},
		{[]string{"repair", "--dry-run", name, "-b"}, Request{Command: "repair", Name: name, DryRun: true, Rebind: true}},
		{[]string{"repair", "--rebind", "--", "-d"}, Request{Command: "repair", Name: "-d", Rebind: true}},
		{[]string{"list"}, Request{Command: "list"}},
		{[]string{"list", "--json"}, Request{Command: "list", JSON: true}},
		{[]string{"list", "-j"}, Request{Command: "list", JSON: true}},
		{[]string{"info", name}, Request{Command: "info", Name: name}},
		{[]string{"get", name}, Request{Command: "get", Name: name}},
		{[]string{"get", name, "log-timestamp"}, Request{Command: "get", Name: name, Key: "log-timestamp"}},
		{[]string{"set", name, "log-rotate-size", "0"}, Request{Command: "set", Name: name, Key: "log-rotate-size", Value: "0"}},
		{[]string{"set", name, "log-rotate-interval", "1w"}, Request{Command: "set", Name: name, Key: "log-rotate-interval", Value: "1w"}},
		{[]string{"reset", name, "log-rotate"}, Request{Command: "reset", Name: name, Key: "log-rotate"}},
		{[]string{"get", name, "restart"}, Request{Command: "get", Name: name, Key: "restart"}},
		{[]string{"get", name, "restart-reset-after"}, Request{Command: "get", Name: name, Key: "restart-reset-after"}},
		{[]string{"set", name, "restart-max-delay", "2s"}, Request{Command: "set", Name: name, Key: "restart-max-delay", Value: "2s"}},
		{[]string{"reset", name, "restart-limit"}, Request{Command: "reset", Name: name, Key: "restart-limit"}},
		{[]string{"get", name, "stop-method"}, Request{Command: "get", Name: name, Key: "stop-method"}},
		{[]string{"set", name, "stop-timeout", "900ms"}, Request{Command: "set", Name: name, Key: "stop-timeout", Value: "900ms"}},
		{[]string{"reset", name, "stop-timeout"}, Request{Command: "reset", Name: name, Key: "stop-timeout"}},
		{[]string{"get", name, "executable"}, Request{Command: "get", Name: name, Key: "executable"}},
		{[]string{"get", name, "arguments"}, Request{Command: "get", Name: name, Key: "arguments"}},
		{[]string{"set", name, "executable", `.\工具 A\app.exe`}, Request{Command: "set", Name: name, Key: "executable", Value: `.\工具 A\app.exe`}},
		{[]string{"reset", name, "arguments"}, Request{Command: "reset", Name: name, Key: "arguments"}},
		{[]string{"set", name, "description", "  中文 & <  "}, Request{Command: "set", Name: name, Key: "description", Value: "  中文 & <  "}},
		{[]string{"set", name, "description", ""}, Request{Command: "set", Name: name, Key: "description"}},
		{[]string{"reset", name, "stderr"}, Request{Command: "reset", Name: name, Key: "stderr"}},
	} {
		got, err := Parse(tc.args)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Parse(%q) = %#v, %v, want %#v", tc.args, got, err, tc.want)
		}
	}
	for _, command := range []string{"run", "start", "stop", "status", "restart", "remove"} {
		r, err := Parse([]string{command, name})
		if err != nil || r.Command != command || r.Name != name {
			t.Errorf("%s: got %#v, %v", command, r, err)
		}
	}
}

func TestForceStopAndRestart(t *testing.T) {
	for _, command := range []string{"stop", "restart"} {
		for _, option := range []string{"-f", "--force"} {
			for _, args := range [][]string{{command, "demo", option}, {command, option, "demo"}} {
				r, err := Parse(args)
				if err != nil || r.Name != "demo" || !r.Force || r.Command != command {
					t.Errorf("%v: %+v, %v", args, r, err)
				}
			}
			r, err := Parse([]string{command, "--", option})
			if err != nil || r.Force || r.Name != option {
				t.Errorf("expected literal task name %q: %+v, %v", option, r, err)
			}
		}
		for _, args := range [][]string{{command, "-f"}, {command, "-f", "demo", "--force"}, {command, "demo", "--force=false"}} {
			if _, err := Parse(args); err == nil {
				t.Errorf("accepted %v", args)
			}
		}
		if !strings.Contains(HelpFor(command), "-f, --force") || !strings.Contains(HelpFor(command), "WM_CLOSE") {
			t.Errorf("incomplete help for %s", command)
		}
	}
}

func TestCopyAndRename(t *testing.T) {
	const name, newName = "测试 服务", "新 服务"
	for _, command := range []string{"copy", "rename"} {
		for _, tc := range []struct {
			args           []string
			source, target string
		}{
			{[]string{command, name, newName}, name, newName},
			{[]string{command, "--", "--help", "-a"}, "--help", "-a"},
			{[]string{command, name, "--", "--autostart"}, name, "--autostart"},
		} {
			got, err := Parse(tc.args)
			want := Request{Command: command, Name: tc.source, NewName: tc.target}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("Parse(%q) = %+v, %v, want %+v", tc.args, got, err, want)
			}
		}
		for _, args := range [][]string{
			{command}, {command, name}, {command, name, newName, "extra"},
			{command, name, name}, {command, "Worker", "worker"},
			{command, "x", ""}, {command, "", "x"}, {command, "../x", "y"}, {command, "x", "CON"},
			{command, name, newName, "-j"}, {command, name, newName, "--replace"},
		} {
			if _, err := Parse(args); err == nil {
				t.Errorf("accepted invalid args %q", args)
			}
		}
	}
	for _, flag := range []string{"-a", "--autostart"} {
		for _, args := range [][]string{
			{"copy", flag, name, newName}, {"copy", name, flag, newName}, {"copy", name, newName, flag},
		} {
			got, err := Parse(args)
			want := Request{Command: "copy", Name: name, NewName: newName, Config: config.Config{Autostart: true}}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("Parse(%q) = %+v, %v, want %+v", args, got, err, want)
			}
		}
	}
}

func TestJSONOptionPlacement(t *testing.T) {
	const name = "测试 服务"
	for _, command := range []string{"info", "status", "check", "events"} {
		for _, flag := range []string{"-j", "--json"} {
			for _, args := range [][]string{{command, flag, name}, {command, name, flag}} {
				got, err := Parse(args)
				want := Request{Command: command, Name: name, JSON: true}
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("Parse(%q) = %+v, %v", args, got, err)
				}
			}
			got, err := Parse([]string{command, flag, "--", "--help"})
			if err != nil || !got.JSON || got.Help || got.Name != "--help" {
				t.Errorf("%s %s -- --help: %+v, %v", command, flag, got, err)
			}
			got, err = Parse([]string{command, "--", flag})
			if err != nil || got.JSON || got.Name != flag {
				t.Errorf("%s -- %s: %+v, %v", command, flag, got, err)
			}
		}
		for _, args := range [][]string{{command, "-j", name, "--json"}, {command, name, "--json=true"}, {command, "--", name, "-j"}} {
			if _, err := Parse(args); err == nil {
				t.Errorf("accepted invalid args %q", args)
			}
		}
	}
}

func TestCheckAllOptions(t *testing.T) {
	for _, all := range []string{"-a", "--all"} {
		r, err := Parse([]string{"check", all})
		if err != nil || !reflect.DeepEqual(r, Request{Command: "check", All: true}) {
			t.Errorf("check %s: %+v, %v", all, r, err)
		}
		for _, json := range []string{"-j", "--json"} {
			for _, args := range [][]string{{"check", all, json}, {"check", json, all}} {
				got, err := Parse(args)
				if err != nil || !reflect.DeepEqual(got, Request{Command: "check", All: true, JSON: true}) {
					t.Errorf("Parse(%q) = %+v, %v", args, got, err)
				}
			}
		}
		literal, err := Parse([]string{"check", "-j", "--", all})
		if err != nil || !reflect.DeepEqual(literal, Request{Command: "check", Name: all, JSON: true}) {
			t.Errorf("check -j -- %s: %+v, %v", all, literal, err)
		}
	}
}

func TestParseAdd(t *testing.T) {
	const exe = `C:\测试 工具\app.exe`
	for _, args := range [][]string{nil, {}, {""}, {"--help", "-h", "-j", "--json", "--", "", "  ", `x"y`, `a b\`, "&", "<", "中文"}} {
		input := []string{"add", "服务 A", exe}
		if args != nil {
			input = append(input, "--")
			input = append(input, args...)
		}
		got, err := Parse(input)
		if err != nil || got.Command != "add" || got.Name != "服务 A" || got.JSON || got.Help ||
			got.Config.Executable != exe || !slices.Equal(got.Config.Arguments, args) {
			t.Errorf("Parse(%q) = %#v, %v", input, got, err)
		}
	}
}

func TestSetArguments(t *testing.T) {
	for _, args := range [][]string{nil, {""}, {"--help", "-h", "-j", "--", "", "  ", `x"y`, `a b\`, "中文", "a\r\nb"}} {
		input := append([]string{"set", "--", "-worker", "arguments", "--"}, args...)
		got, err := Parse(input)
		if err != nil || got.Command != "set" || got.Name != "-worker" || got.Key != "arguments" || got.Help ||
			!slices.Equal(got.Config.Arguments, args) {
			t.Errorf("Parse(%q) = %#v, %v", input, got, err)
		}
	}
}

func TestHelpForAllCommands(t *testing.T) {
	root := HelpFor("")
	for _, name := range []string{"add", "list", "info", "status", "events", "log", "start", "stop", "restart", "get", "set", "reset", "copy", "rename", "export", "import", "remove", "check", "repair", "version", "help", "run"} {
		t.Run(name, func(t *testing.T) {
			for _, args := range [][]string{{name, "-h"}, {name, "--help"}, {"help", name}} {
				r, err := Parse(args)
				if err != nil || !r.Help || r.Command != name {
					t.Fatalf("%q: %+v, %v", args, r, err)
				}
			}
			text := HelpFor(name)
			if text == root || !strings.Contains(text, "backrun "+name) || !strings.Contains(text, "-h, --help") {
				t.Errorf("missing command help: %q", text)
			}
			if name != "run" && !strings.Contains(text, "示例") {
				t.Error("missing example")
			}
		})
	}
	if !strings.Contains(root, "  help [<subcmd>]") || strings.Contains(root, "  run <name>") || !strings.Contains(HelpFor("list"), "-j, --json") {
		t.Fatal("unexpected public command list or list options")
	}
	if !strings.Contains(root, "  events [<name>]") {
		t.Fatal("missing events usage")
	}
	if !strings.Contains(root, "  copy <name> <new-name> [-a | --autostart]") ||
		!strings.Contains(root, "  rename <name> <new-name>") ||
		!strings.Contains(HelpFor("copy"), "-a, --autostart") || strings.Contains(HelpFor("rename"), "--autostart") {
		t.Fatal("unexpected copy or rename usage")
	}
	for _, option := range []string{"-n, --limit", "-j, --json", "-r, --reverse", "-s, --system"} {
		if !strings.Contains(HelpFor("events"), option) || strings.Contains(HelpFor("log"), option) {
			t.Errorf("expected %q only in events help", option)
		}
	}
	if !strings.Contains(root, "  log <name>") {
		t.Fatal("missing log usage")
	}
	for _, option := range []string{"-o, --stdout", "-e, --stderr", "-g, --gui"} {
		if !strings.Contains(HelpFor("log"), option) || strings.Contains(HelpFor("events"), option) {
			t.Errorf("expected %q only in log help", option)
		}
	}
	for _, name := range []string{"info", "status", "check"} {
		usage := name + " <name> [-j | --json]"
		if name == "check" {
			usage = "check (<name> | -a | --all) [-j | --json]"
		}
		help := HelpFor(name)
		if !strings.Contains(root, "  "+usage) || !strings.Contains(help, "backrun "+usage) ||
			!strings.Contains(help, "-j, --json") || !strings.Contains(help, "JSON 对象") {
			t.Errorf("missing %s usage or incorrect JSON help", name)
		}
	}
	if !strings.Contains(HelpFor("check"), "-a, --all") || !strings.Contains(HelpFor("check"), "backrun check --all") {
		t.Fatal("missing check --all help")
	}
	for _, name := range []string{"list", "events"} {
		if !strings.Contains(HelpFor(name), "JSON 数组") {
			t.Errorf("incorrect %s JSON help", name)
		}
	}
}

func TestHelpInvalidTopic(t *testing.T) {
	for _, args := range [][]string{{"help", "unknown"}, {"help", ""}, {"help", "add", "extra"}} {
		r, err := Parse(args)
		if err == nil || r.Command != "help" || r.Help {
			t.Errorf("expected error with help usage for %q, got %+v, %v", args, r, err)
		}
	}
}

func TestOptionAliases(t *testing.T) {
	for _, c := range commands() {
		seen := map[string]bool{}
		for _, opt := range c.flags() {
			if len(opt.short) != 2 || opt.short[0] != '-' || !strings.HasPrefix(opt.long, "--") || len(opt.long) < 3 || seen[opt.long] || seen[opt.short] {
				t.Fatalf("%s: missing or conflicting aliases %q, %q", c.name, opt.short, opt.long)
			}
			seen[opt.long], seen[opt.short] = true, true
			var tail []string
			if slices.Contains([]string{"info", "status", "check", "repair", "log", "stop", "restart"}, c.name) && opt.long != helpOption.long && opt.long != "--all" {
				tail = []string{"demo"}
			}
			if c.name == "events" && opt.long == "--limit" {
				tail = []string{"3"}
			}
			if c.name == "export" && opt.long != helpOption.long {
				tail = []string{"demo", "task.xml"}
			}
			if c.name == "copy" && opt.long != helpOption.long {
				tail = []string{"demo", "other"}
			}
			if c.name == "import" && opt.long != helpOption.long {
				if opt.long == "--name" {
					tail = append(tail, "copy")
				}
				tail = append(tail, "task.xml")
			}
			if c.name == "add" && opt.long != helpOption.long {
				switch opt.metavar {
				case "NAME=VALUE":
					tail = append(tail, "MODE=prod")
				case "NAME":
					tail = append(tail, "MODE")
				case "<duration>":
					tail = append(tail, "1m")
				case "":
				default:
					value, err := (config.Config{}).Get(strings.TrimPrefix(opt.long, "--"))
					if err != nil {
						t.Fatal(err)
					}
					tail = append(tail, value)
				}
				tail = append(tail, "demo", "app.exe")
			}
			a, e1 := Parse(append([]string{c.name, opt.short}, tail...))
			b, e2 := Parse(append([]string{c.name, opt.long}, tail...))
			if e1 != nil || e2 != nil || !reflect.DeepEqual(a, b) {
				t.Fatalf("%s: aliases differ: %+v %v / %+v %v", c.name, a, e1, b, e2)
			}
		}
	}
	for _, args := range [][]string{{"list", "-j", "--help"}, {"list", "-h", "--json"}, {"info", "-j", "--help"}, {"status", "demo", "-h"}} {
		if r, err := Parse(args); err != nil || !r.Help {
			t.Fatalf("%v: %+v %v", args, r, err)
		}
	}
	for _, args := range [][]string{{"bogus", "-h"}, {"remove", "-j"}, {"start", "--json"}, {"list", "-x"}, {"-h", "bad"}} {
		if _, err := Parse(args); err == nil {
			t.Errorf("accepted invalid options: %v", args)
		}
	}
}

func TestOptionLikeOperands(t *testing.T) {
	for _, name := range []string{"-h", "--help", "-j", "--json", "--", "-worker"} {
		for _, command := range []string{"run", "status", "info", "remove", "get", "events", "log"} {
			r, err := Parse([]string{command, "--", name})
			if err != nil || r.Help || r.Name != name {
				t.Fatalf("%s -- %s: %+v, %v", command, name, r, err)
			}
		}
		r, err := Parse([]string{"set", "app", "description", name})
		if err != nil || r.Help || r.Value != name {
			t.Errorf("description %q: %+v, %v", name, r, err)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	for _, args := range [][]string{
		{"unknown"}, {"--help", "x"}, {"list", "--all"}, {"list", "--json", "x"}, {"list", "-j", "--json"},
		{"-v", "x"}, {"--version", "x"}, {"version", "x"}, {"version", "-j"},
		{"check"}, {"check", "-j"}, {"check", ""}, {"check", "x", "y"}, {"check", "../x"},
		{"check", "x", "--dry-run"}, {"check", "x", "-j=false"},
		{"check", "x", "-a"}, {"check", "--all", "x"}, {"check", "-j", "--all", "--", "-x"},
		{"check", "-a", "--all"}, {"check", "--all=true"}, {"check", "-a", "-j", "--json"},
		{"logs"}, {"events", ""}, {"events", "../x"}, {"events", "x", "y"}, {"events", "--name", "x"},
		{"events", "-n"}, {"events", "--limit="}, {"events", "-n", "-1"}, {"events", "--limit=-0"},
		{"events", "-n", "1.2"}, {"events", "-n", "9223372036854775808"}, {"events", "-n", "0", "--limit=2"},
		{"events", "x", "-j=true"}, {"events", "-n", "--json"},
		{"events", "x", "-s"}, {"events", "--system", "x"}, {"events", "-s", "--", "--reverse"},
		{"events", "-r", "--reverse"}, {"events", "--system", "-s"}, {"events", "--system=true"}, {"events", "-r=1"},
		{"events", "x", "-o"}, {"events", "-e"}, {"events", "--gui"},
		{"log"}, {"log", ""}, {"log", "-g"}, {"log", "../x"}, {"log", "x", "y"},
		{"log", "x", "--stdout", "-e"}, {"log", "--stderr", "x", "-o"}, {"log", "-o", "x", "--stdout"},
		{"log", "x", "-g", "--gui"}, {"log", "--stderr=true", "x"}, {"log", "-g=false", "x"},
		{"log", "x", "-j"}, {"log", "--system"}, {"log", "x", "--reverse"}, {"log", "x", "-n", "2"},
		{"repair", ""}, {"repair", "x", "y"}, {"repair", "-b"}, {"repair", "--rebind", "-d"},
		{"repair", "x", "-d", "--dry-run"}, {"repair", "-b", "x", "--rebind"}, {"repair", "../x"},
		{"repair", "x", "--rebind=true"}, {"repair", "-j"},
		{"info"}, {"info", "-j"}, {"info", "--json", ""}, {"info", "../x"}, {"info", "x", "y"},
		{"info", "-x", "demo"}, {"status"}, {"status", "-j"}, {"status", "--json", ""}, {"status", "x", "y"},
		{"copy", "x", "y", "-a", "--autostart"}, {"copy", "--autostart=false", "x", "y"},
		{"rename", "-a", "x", "y"}, {"rename", "x", "y", "--autostart"},
		{"add"}, {"add", "x"}, {"add", "x", "--", "cmd"}, {"add", "x", "app.exe", "arg"},
		{"add", "x", ""}, {"add", "../x", "app.exe"}, {"add", "x", "app.exe", "--", "\x00"},
		{"get"}, {"get", ""}, {"get", "../x"}, {"get", "x", ""}, {"get", "x", "restart", "extra"},
		{"set", "x", "stdout"}, {"reset", "x"}, {"reset", "x", "stderr", "path"},
		{"get", "x", "unknown"}, {"set", "x", "args", "arg"}, {"reset", "x", "unknown"},
		{"get", "x", "arguments", "extra"}, {"reset", "x", "arguments", "--"}, {"reset", "x", "executable"},
		{"set", "x", "arguments"}, {"set", "x", "arguments", "value"}, {"set", "x", "arguments", "--", "a\x00b"},
		{"set", "x", "executable", ""}, {"set", "x", "executable", "x.exe", "--", "extra"},
		{"set", "x", "restart-delay", "0s"}, {"set", "x", "autostart", "yes"},
		{"set", "x", "autostart-delay", "-1s"}, {"set", "x", "autostart-delay", "500ms"},
		{"set", "x", "restart-max-delay", ""}, {"set", "x", "restart-limit", "1.5"}, {"set", "x", "restart-reset-after", "0s"},
		{"set", "x", "stop-method", "wm-quit"}, {"set", "x", "stop-timeout", "0s"}, {"start", "x", "--force"},
		{"run"}, {"stop", ""}, {"restart", "x", "y"}, {"status", " x"}, {"remove", `a\b`},
	} {
		if _, err := Parse(args); err == nil {
			t.Errorf("accepted invalid args %q", args)
		}
	}
}

func TestListJSON(t *testing.T) {
	for _, tasks := range [][]scheduler.Task{nil, {}} {
		var out bytes.Buffer
		if err := list(&out, tasks, true); err != nil || string(bytes.TrimSpace(out.Bytes())) != "[]" {
			t.Fatalf("empty list = %q, %v", out.String(), err)
		}
	}
	code := uint32(0x80070002)
	tasks := []scheduler.Task{
		{Name: "测试 & A", State: "Ready", Config: config.Config{Arguments: []string{"private"}}},
		{Name: "B", State: "Running", Config: config.Config{Autostart: true}, LastRun: "2026-12-24 10:00:00", LastResult: &code},
	}
	var out bytes.Buffer
	if err := list(&out, tasks, true); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("expected only JSON on stdout, got %q: %v", out.String(), err)
	}
	message := resultcode.Describe(&code)
	if message == nil || *message == "" {
		t.Fatalf("expected Windows message for 0x%08X", code)
	}
	want := []map[string]any{
		{"name": "测试 & A", "state": "Ready", "autostart": false, "lastResult": nil, "lastResultMessage": nil},
		{"name": "B", "state": "Running", "autostart": true, "lastRun": "2026-12-24 10:00:00", "lastResult": float64(code), "lastResultMessage": *message},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("list = %#v, want %#v", got, want)
	}
}

func TestListJSONPropagatesWriteError(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	r.Close()
	if err := list(w, nil, true); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("closed pipe returned %v", err)
	}
}

func TestPrintEvents(t *testing.T) {
	now := time.Date(2026, 12, 27, 14, 5, 6, 0, time.Local)
	entries := []eventlog.Entry{
		{Time: now, ID: 202, Level: "warning", Scope: "task", Name: "程序", Message: "计划重启"},
		{Time: now.Add(-time.Second), ID: 401, Level: "info", Scope: "system", Message: "程序事件"},
		{Time: now.Add(-2 * time.Second), ID: 104, Level: "error", Scope: "task", Name: "B\tC", Message: "失败\r\n\x1b[2J"},
	}
	want := []string{
		"2026-12-27 14:05:04\t错误\t104\t任务 · \"B\\tC\"\t\"失败\\r\\n\\x1b[2J\"",
		"2026-12-27 14:05:05\t信息\t401\t程序\t程序事件",
		"2026-12-27 14:05:06\t警告\t202\t任务 · 程序\t计划重启",
	}
	for _, reverse := range []bool{false, true} {
		newest, oldest := 2, 0
		if reverse {
			newest, oldest = 0, 2
			slices.Reverse(want)
		}
		var out bytes.Buffer
		if err := printEvents(&out, slices.Clone(entries), Request{Reverse: reverse}); err != nil {
			t.Fatal(err)
		}
		rows := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		if !strings.Contains(rows[0], "来源") || !slices.Equal(rows[1:], want) {
			t.Fatalf("unexpected events output: %q", out.String())
		}
		out.Reset()
		if err := printEvents(&out, slices.Clone(entries), Request{Reverse: reverse, JSON: true}); err != nil {
			t.Fatal(err)
		}
		var got []map[string]any
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || len(got) != 3 ||
			got[newest]["time"] != now.Format(time.RFC3339) || got[newest]["name"] != "程序" ||
			got[newest]["id"] != float64(202) || got[newest]["level"] != "warning" ||
			got[newest]["scope"] != "task" || got[1]["scope"] != "system" || got[1]["name"] != "" ||
			got[oldest]["message"] != entries[2].Message {
			t.Fatalf("unexpected events JSON: %q, %v", out.String(), err)
		}
	}
}

func TestPrintEventsEmptyAndWriteFailure(t *testing.T) {
	r, w := io.Pipe()
	r.Close()
	defer w.Close()
	for _, asJSON := range []bool{false, true} {
		var out bytes.Buffer
		if err := printEvents(&out, nil, Request{JSON: asJSON}); err != nil {
			t.Fatal(err)
		}
		if (asJSON && out.String() != "[]\n") || (!asJSON && !strings.Contains(out.String(), "未找到")) {
			t.Fatalf("empty events JSON=%t: %q", asJSON, out.String())
		}
		if err := printEvents(w, nil, Request{JSON: asJSON}); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("closed pipe JSON=%t: %v", asJSON, err)
		}
	}
}
