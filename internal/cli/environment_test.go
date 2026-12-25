package cli

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
)

func TestAddEnvironment(t *testing.T) {
	params := []string{"--env", "ONLY_IN_ARGUMENTS=1", "-X", "-U"}
	args := []string{
		"add", "-E", "MODE=prod", "demo", "--env=EMPTY=", `C:\app.exe`,
		"-X", `PATH=D:\bin;%PATH%`, "--unset-env", "HTTP_PROXY",
		"--env", "中文=  x=y & z  ", "-U=HTTPS_PROXY", "--",
	}
	r, err := Parse(append(args, params...))
	if err != nil {
		t.Fatal(err)
	}
	want := []config.EnvVar{
		{Name: "MODE", Value: "prod"}, {Name: "EMPTY"},
		{Name: "PATH", Value: `D:\bin;%PATH%`, Expand: true},
		{Name: "HTTP_PROXY", Unset: true}, {Name: "中文", Value: "  x=y & z  "},
		{Name: "HTTPS_PROXY", Unset: true},
	}
	if !slices.Equal(r.Config.Environment, want) || !slices.Equal(r.Config.Arguments, params) {
		t.Fatalf("unexpected configuration: %+v", r.Config)
	}
}

func TestEnvironmentCommands(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want config.EnvVar
	}{
		{[]string{"set", "demo", "env", "MODE=two=words"}, config.EnvVar{Name: "MODE", Value: "two=words"}},
		{[]string{"set", "demo", "env-expand", "PATH=%Path%"}, config.EnvVar{Name: "PATH", Value: "%Path%", Expand: true}},
		{[]string{"set", "demo", "unset-env", "MODE"}, config.EnvVar{Name: "MODE", Unset: true}},
		{[]string{"get", "demo", "env"}, config.EnvVar{}},
		{[]string{"get", "demo", "env", "MODE"}, config.EnvVar{Name: "MODE"}},
		{[]string{"reset", "demo", "env"}, config.EnvVar{}},
		{[]string{"reset", "demo", "env", "Path"}, config.EnvVar{Name: "Path"}},
	} {
		r, err := Parse(tc.args)
		if err != nil || r.Command != tc.args[0] || r.Name != "demo" || r.Key != tc.args[2] || r.Env != tc.want || r.Value != "" {
			t.Errorf("Parse(%q) = %+v, %v", tc.args, r, err)
		}
	}
}

func TestInvalidEnvironmentCommands(t *testing.T) {
	for _, args := range [][]string{
		{"add", "demo", `C:\app.exe`, "-E", "Mode=private", "--env", "mode=other"},
		{"add", "demo", `C:\app.exe`, "-E", "Mode=private", "-U", "MODE"},
		{"add", "demo", `C:\app.exe`, "--env-expand=Mode=private", "-E", "MODE="},
		{"add", "demo", `C:\app.exe`, "-U"},
		{"set", "demo", "env", "private"},
		{"set", "demo", "env-expand", "=private"},
		{"set", "demo", "unset-env", "MODE=private"},
		{"set", "demo", "env", "MODE", "private"},
		{"get", "demo", "env", ""},
		{"reset", "demo", "env", ""}, // An empty argument must never clear all rules.
		{"reset", "demo", "env", "MODE=private"},
		{"get", "demo", "env-expand", "MODE"},
		{"reset", "demo", "unset-env"},
		{"get", "demo", "restart", "extra"},
		{"reset", "demo", "restart", "extra"},
	} {
		if _, err := Parse(args); err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("Parse(%q): expected a diagnostic without the value, got %v", args, err)
		}
	}
}

func TestEnvironmentSummariesAndLookup(t *testing.T) {
	c := config.Config{Executable: `C:\worker.exe`, Environment: []config.EnvVar{
		{Name: "MODE", Value: "private literal"},
		{Name: "Path", Value: "private;%PATH%", Expand: true},
		{Name: "EMPTY"},
		{Name: "HIDDEN", Unset: true},
	}}
	const rows = "env\tMODE\tset\nenv\tPath\texpand\nenv\tEMPTY\tset\nenv\tHIDDEN\tunset\n"
	for _, key := range []string{"", "env"} {
		var out bytes.Buffer
		if err := get(&out, c, key); err != nil || out.String() != rows {
			t.Errorf("get %q: %q, %v", key, out.String(), err)
		}
	}
	for _, asJSON := range []bool{false, true} {
		var out bytes.Buffer
		if err := info(&out, scheduler.Task{Config: c}, asJSON); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "private") || !strings.Contains(out.String(), "MODE") {
			t.Errorf("unexpected info: %s", out.String())
		}
		if asJSON {
			var result struct{ Environment []map[string]string }
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Environment) != len(c.Environment) {
				t.Fatalf("unexpected rule count: %d", len(result.Environment))
			}
			for i, item := range result.Environment {
				if len(item) != 2 || item["name"] != c.Environment[i].Name || item["action"] == "" {
					t.Errorf("unexpected environment summary: %v", item)
				}
			}
		}
	}
	for name, want := range map[string]string{"mode": "private literal\n", "PATH": "private;%PATH%\n", "empty": "\n"} {
		var out bytes.Buffer
		if err := getEnvValue(&out, c, name); err != nil || out.String() != want {
			t.Errorf("get env %q: %q, %v", name, out.String(), err)
		}
	}
	for _, name := range []string{"hidden", "SystemRoot"} {
		var out bytes.Buffer
		if err := getEnvValue(&out, c, name); err == nil || out.Len() != 0 {
			t.Errorf("get env %q should fail with no stdout", name)
		}
	}
}
