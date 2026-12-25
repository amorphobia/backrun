package config

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParseEnv(t *testing.T) {
	for _, tc := range []struct {
		key, arg string
		want     EnvVar
	}{
		{"env", "EMPTY=", EnvVar{Name: "EMPTY"}},
		{"env", "中文=  x=y\t%PATH%\r\n ", EnvVar{Name: "中文", Value: "  x=y\t%PATH%\r\n "}},
		{"env-expand", "Path=C:\\Tools;%Path%", EnvVar{Name: "Path", Value: "C:\\Tools;%Path%", Expand: true}},
		{"unset-env", "App Mode", EnvVar{Name: "App Mode", Unset: true}},
	} {
		got, err := ParseEnv(tc.key, tc.arg)
		if !IsEnvKey(tc.key) || err != nil || got != tc.want {
			t.Errorf("%s: got %#v, %v, want %#v", tc.key, got, err, tc.want)
		}
	}
	if IsEnvKey("restart") {
		t.Fatal("treated a scalar key as an environment operation")
	}
	for _, name := range []string{"", " ", "\t", " x", "x ", "x\u3000", "x\ny", "=C:", "A=B", "\x00", "x\xff", "x\uffff"} {
		if ValidateEnvName(name) == nil {
			t.Errorf("invalid name accepted: %q", name)
		}
	}
	for _, tc := range [][2]string{
		{"env", "SECRET"}, {"env", "=SECRET"}, {"env", "KEY=SECRET\x00"},
		{"env-expand", "KEY=SECRET\ufffe"}, {"unset-env", "KEY=SECRET"}, {"other", "KEY=SECRET"},
	} {
		v, err := ParseEnv(tc[0], tc[1])
		if err == nil || strings.Contains(err.Error(), "SECRET") || v != (EnvVar{}) {
			t.Errorf("invalid %s was not safely rejected: %#v, %v", tc[0], v, err)
		}
	}
}

func TestEnvironmentEditsPreserveOriginal(t *testing.T) {
	a := EnvVar{Name: "A", Value: "x"}
	b := EnvVar{Name: "B", Unset: true}
	base := Config{Executable: "C:\\a.exe", Environment: []EnvVar{a, b}}
	override := EnvVar{Name: "a", Value: "%A%", Expand: true}
	updated := base.WithEnv(override)
	if got, ok := updated.LookupEnv("A"); !ok || got != override || len(updated.Environment) != 2 {
		t.Fatalf("case-insensitive replacement failed: %#v", updated.Environment)
	}
	empty := EnvVar{Name: "C"}
	added := updated.WithEnv(empty)
	if got, ok := added.LookupEnv("c"); !ok || got != empty {
		t.Fatal("empty value treated as missing")
	}
	reset := added.ResetEnv("b")
	if _, ok := reset.LookupEnv("B"); ok || !slices.Equal(reset.Environment, []EnvVar{override, empty}) {
		t.Fatalf("unexpected rules after reset: %#v", reset.Environment)
	}
	if !slices.Equal(base.Environment, []EnvVar{a, b}) || !slices.Equal(added.Environment, []EnvVar{override, b, empty}) {
		t.Fatal("update or reset changed original config")
	}
	if added.ResetEnv("").Environment != nil || reset.ResetEnv("a").ResetEnv("C").Environment != nil ||
		!reflect.DeepEqual(added, added.ResetEnv("unknown")) {
		t.Fatal("reset did not restore inheritance or changed another rule")
	}
}

func TestEnvironmentXML(t *testing.T) {
	c := Config{
		Executable: "C:\\a.exe", Arguments: []string{"", "x=y"}, Restart: "always",
		Environment: []EnvVar{
			{Name: "EMPTY"}, {Name: "Proxy", Unset: true},
			{Name: "PATH", Expand: true, Value: "C:\\测试;%PATH%"},
			{Name: "中文 & 说明", Value: "  \t中文\r\n<&>]]>\"' = %PATH% "},
			{Name: "HTTP_PROXY", Unset: true},
		},
	}
	data, err := Encode(c)
	if err != nil || !strings.Contains(data, `<Environment><Variable name="EMPTY"></Variable><Unset name="Proxy"></Unset><Variable name="PATH" expand="true">`) {
		t.Fatalf("unexpected environment XML: %s, %v", data, err)
	}
	got, err := Decode(data)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("round trip: %#v, %v", got, err)
	}
	data, err = Encode(c.ResetEnv(""))
	if err != nil || strings.Contains(data, "Environment") {
		t.Fatalf("expected original XML without environment: %s, %v", data, err)
	}
}

func TestRejectInvalidEnvironment(t *testing.T) {
	for _, rules := range [][]EnvVar{
		{{Name: ""}}, {{Name: "X", Value: "SECRET\x00"}}, {{Name: "X", Unset: true, Value: "SECRET"}},
		{{Name: "X", Unset: true, Expand: true}}, {{Name: "Path", Value: "SECRET"}, {Name: "PATH", Unset: true}},
		// Both names would map to the same uppercase environment block entry.
		{{Name: "ID", Value: "SECRET"}, {Name: "ıd", Unset: true}},
	} {
		c := Config{Executable: "C:\\a.exe", Environment: rules}
		if _, err := Encode(c); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("invalid rule accepted or disclosed: %v", err)
		}
	}
	const prefix = `<Backrun xmlns="urn:backrun:task" version="1"><Process><Executable>C:\a.exe</Executable></Process><Environment>`
	const suffix = `</Environment></Backrun>`
	for _, fragment := range []string{
		`<Variable/>`, `<Unset name=" "/>`, `<Variable name="X" name="Y"/>`, `<Variable name="X=Y"/>`,
		`<Variable name="A"/><Unset name="a"/>`, `<Variable name="A"/><Variable name="a"/>`,
		`<Unset name="X">SECRET</Unset>`, `<Unset name="X" expand="false"/>`,
		`<Variable name="X" expand="SECRET"/>`, `<Variable name="X" other="SECRET"/>`,
		`<Variable name="X">&SECRET;</Variable>`, `<Variable name="X"><SECRET/></Variable>`,
		`<Variable name="X" xmlns=""/>`, `<Variable name="X" xmlns:f="urn:foo" f:expand="true"/>`,
		`</Environment><Environment>`, `</Environment><Variable name="X"/><Environment>`,
	} {
		if _, err := Decode(prefix + fragment + suffix); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("invalid XML accepted or disclosed for %q: %v", fragment, err)
		}
	}
}
