package cli

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/scheduler"
	"github.com/amorphobia/backrun/internal/taskfile"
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

func TestTransferOutput(t *testing.T) {
	task := scheduler.Task{Name: "Demo", Command: `C:\backrun.exe`, Config: config.Config{
		Executable: `C:\app.exe`, Arguments: []string{"private-arg", ""}, AutostartDelay: 30 * time.Second,
		Environment: []config.EnvVar{{Name: "MODE", Value: "private-env"}},
		Stdout:      `C:\worker.log`, LogTimestamp: "stdout", LogRotate: "startup", LogRotateSize: "1GiB", LogRotateInterval: "weekly", LogRotateKeep: "4",
		Restart: "on-failure", RestartMaxDelay: "2m", RestartLimit: "4", RestartResetAfter: "3m",
		StopMethod: "ctrl-c", StopTimeout: "30s",
	}}
	var out bytes.Buffer
	if err := previewImport(&out, task, "新建"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "private") || !strings.Contains(out.String(), "MODE") || !strings.Contains(out.String(), task.Config.Executable) {
		t.Fatalf("bad preview: %q", out.String())
	}
	for _, row := range []string{"登录自启    关闭，保留延迟 30 秒", "最大延迟    2m", "重启上限    4 次", "稳定时长    3m",
		"日志时间戳  stdout", "日志轮转    startup", "轮转大小    1GiB", "轮转周期    weekly", "保留份数    4",
		"停止方式    ctrl-c", "停止超时    30s"} {
		if !strings.Contains(out.String(), row) {
			t.Errorf("preview missing %q: %s", row, out.String())
		}
	}
	out.Reset()
	r := Request{File: "-"}
	if err := exportTask(r, task, &out); err != nil {
		t.Fatal(err)
	}
	name, got, err := taskfile.Read("-", &out)
	if err != nil || name != task.Name || !reflect.DeepEqual(got, task.Config) {
		t.Fatalf("unusable stdout: %q, %+v, %v", name, got, err)
	}
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	if err := exportTask(r, task, writer); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("lost write failure: %v", err)
	}

	r.File = filepath.Join(t.TempDir(), "task.xml")
	if err := exportTask(r, task, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := exportTask(r, task, io.Discard); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("missing conflict error: %v", err)
	}
}
