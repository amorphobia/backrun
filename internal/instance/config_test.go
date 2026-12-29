package instance

import (
	"slices"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
)

func TestProcessSettings(t *testing.T) {
	base := config.Config{
		Executable: `D:\Tools\worker.exe`,
		Environment: []config.EnvVar{
			{Name: "Path", Value: "%PATH%;extra", Expand: true},
			{Name: "MODE", Value: "prod"},
		},
	}
	equivalent := config.Config{
		Description: "new", Autostart: true, AutostartDelay: 90 * time.Second,
		Executable: `D:\tools\worker.exe`, Arguments: []string{}, WorkingDirectory: `d:\Tools\.`,
		Environment: []config.EnvVar{
			{Name: "mode", Value: "prod"},
			{Name: "PATH", Value: "%PATH%;extra", Expand: true},
		},
		Stdin: "NUL", Stdout: `\\.\NUL`, Restart: "never", RestartDelay: "5000ms",
	}
	if keys := ChangedKeys(base, equivalent); keys == nil || len(keys) != 0 {
		t.Fatalf("equivalent settings: %v", keys)
	}
	if base.Environment[0].Name != "Path" || equivalent.Environment[0].Name != "mode" {
		t.Fatal("comparison mutated a saved task")
	}
	other := config.Config{
		Executable: `D:\Other\worker.exe`, Arguments: []string{"--foo", "bar"},
		Stdin: `D:\in`, Stdout: `D:\out`, Stderr: `D:\err`, Restart: "always", RestartDelay: "1s",
	}
	want := []string{"executable", "arguments", "working-directory", "env", "stdin", "stdout", "stderr", "restart", "restart-delay"}
	if keys := ChangedKeys(base, other); !slices.Equal(keys, want) {
		t.Fatalf("got %v, want %v", keys, want)
	}
	for _, test := range []struct {
		before, after config.Config
		key           string
	}{
		{config.Config{}, config.Config{Arguments: []string{""}}, "arguments"},
		{config.Config{Arguments: []string{"a b"}}, config.Config{Arguments: []string{"a", "b"}}, "arguments"},
		{config.Config{Environment: []config.EnvVar{{Name: "A"}}}, config.Config{Environment: []config.EnvVar{{Name: "A", Unset: true}}}, "env"},
		{config.Config{Environment: []config.EnvVar{{Name: "A", Value: "%A%"}}}, config.Config{Environment: []config.EnvVar{{Name: "A", Value: "%A%", Expand: true}}}, "env"},
		{config.Config{Environment: []config.EnvVar{{Name: "A", Value: "v"}}}, config.Config{Environment: []config.EnvVar{{Name: "A", Value: "V"}}}, "env"},
	} {
		if keys := ChangedKeys(test.before, test.after); !slices.Equal(keys, []string{test.key}) {
			t.Errorf("expected %s, got %v", test.key, keys)
		}
	}
}

func TestBuildMetadataComparison(t *testing.T) {
	current := Runtime{Version: "0.12.0", Revision: "1234567a"}
	for _, tc := range []struct {
		version, revision string
		modified          bool
		want              string
	}{
		{"0.12.0", "1234567a", false, VersionSame},
		{"0.12.0", "1234567b", false, VersionDifferent},
		{"0.12.0", "1234567a", true, VersionDifferent},
		{"0.11.0", "", false, VersionDifferent},
		{"0.12.0", "", false, VersionUnknown},
	} {
		other := Runtime{Version: tc.version, Revision: tc.revision, Modified: tc.modified}
		if got := other.compareMetadata(current); got != tc.want || current.compareMetadata(other) != tc.want {
			t.Errorf("%+v: got %s, want %s", tc, got, tc.want)
		}
	}
	current.Modified = true
	if current.compareMetadata(current) != VersionUnknown {
		t.Fatal("same dirty revision cannot confirm identical builds")
	}
}

func TestDisplayChangedKeys(t *testing.T) {
	var d *Details
	if d.ConfigText() != "未知" {
		t.Fatal("unknown runtime")
	}
	d = &Details{ConfigState: ConfigPending, ChangedKeys: []string{"arguments", "env", "private-value"}}
	if text := d.ConfigText(); text != "待重启（启动参数、环境变量）" {
		t.Fatal(text)
	}
}
