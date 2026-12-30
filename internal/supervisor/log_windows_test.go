package supervisor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
)

func runLogTask(t *testing.T, c config.Config) {
	t.Helper()
	log := &events{write: func(id uint32, msg eventlog.Message) error {
		switch id {
		case eventlog.LogWrite, eventlog.LogRotate, eventlog.LogCleanup:
			t.Error(msg.Text(id))
		}
		return nil
	}}
	if code := run(c, log, nil, allowRetry); code != 0 {
		t.Fatalf("unexpected task exit %#x", code)
	}
}

func checkLog(t *testing.T, path, want string, stamped bool) {
	t.Helper()
	got := read(t, path)
	if stamped {
		const layout = "2006-01-02 15:04:05.000 "
		if len(got) < len(layout) {
			t.Fatalf("%s: short timestamp: %q", filepath.Base(path), got)
		}
		if _, err := time.Parse(layout, got[:len(layout)]); err != nil {
			t.Fatalf("%s: missing timestamp: %v", filepath.Base(path), err)
		}
		got = got[len(layout):]
	}
	if got != want {
		t.Fatalf("%s: got %d bytes starting with %.32q, want %d starting with %.32q", filepath.Base(path), len(got), got, len(want), want)
	}
}

func singleArchive(t *testing.T, dir string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "out.*.log"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("expected one archive, got %v, %v", paths, err)
	}
	return paths[0]
}

func TestLogStreamModes(t *testing.T) {
	// Inspect the actual inherited handles in the child. Direct writes and
	// pipe forwarding can otherwise produce indistinguishable log files.
	for _, tc := range []struct {
		stamp, rotate string
		out, stderr   string
	}{
		{"off", "startup", "disk", "disk"},
		{"off", "online", "pipe", "pipe"},
		{"stdout", "off", "pipe", "disk"},
		{"stderr", "startup", "disk", "pipe"},
		{"both", "off", "pipe", "pipe"},
	} {
		t.Run(tc.stamp+"-"+tc.rotate, func(t *testing.T) {
			dir := t.TempDir()
			c := helper(t, dir, "stream-types")
			c.Stdout, c.Stderr = filepath.Join(dir, "out.log"), filepath.Join(dir, "err.log")
			c.LogTimestamp, c.LogRotate = tc.stamp, tc.rotate
			runLogTask(t, c)
			checkLog(t, c.Stdout, tc.out, tc.stamp == "stdout" || tc.stamp == "both")
			checkLog(t, c.Stderr, tc.stderr, tc.stamp == "stderr" || tc.stamp == "both")
		})
	}
}

func TestLogMergedHandoff(t *testing.T) {
	dir := t.TempDir()
	c := helper(t, dir, "handoff-streams")
	c.Stdin, c.Stdout = filepath.Join(dir, "in"), filepath.Join(dir, "out.log")
	c.Stderr = c.Stdout
	c.LogTimestamp, c.LogRotate, c.LogRotateSize = "both", "online", "128KiB"
	// The first line exceeds the pipe buffer and the rotation threshold.
	// The second line ends with writes to both handles and no final newline.
	first := strings.Repeat("日志\x00\xff", 32<<10) + "\r\n"
	last := strings.Repeat("tail", 24<<10)
	if err := os.WriteFile(c.Stdin, []byte(first+last), 0600); err != nil {
		t.Fatal(err)
	}
	runLogTask(t, c)
	checkLog(t, singleArchive(t, dir), first, true)
	checkLog(t, c.Stdout, last+"outerr", true)
}

func TestLogRotationOnRetry(t *testing.T) {
	dir := t.TempDir()
	c := helper(t, dir, "retry")
	c.Stdout = filepath.Join(dir, "out.log")
	c.Restart, c.RestartDelay, c.RestartLimit = "on-failure", "1ms", "1"
	c.LogRotate, c.LogRotateSize = "startup", "5"
	runLogTask(t, c)
	checkLog(t, singleArchive(t, dir), "round", false)
	checkLog(t, c.Stdout, "round", false)
}

func TestLogPipeCleanupOnFailure(t *testing.T) {
	for _, stage := range []string{"stderr", "launch"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			c := helper(t, dir, "mark")
			c.Stdout, c.Stderr = filepath.Join(dir, "out.log"), filepath.Join(dir, "err.log")
			c.LogRotate, c.LogTimestamp = "online", "both"
			want := uint32(failureBase | eventlog.Stream)
			if stage == "stderr" {
				c.Stderr = dir // stdout already has a pipe reader.
			} else {
				c.Executable = filepath.Join(dir, "missing.exe")
				want = failureBase | eventlog.Process
			}
			done := make(chan uint32, 1)
			go func() { done <- run(c, discardEvents(), nil, allowRetry) }()
			select {
			case code := <-done:
				if code != want {
					t.Fatalf("exit %#x, want %#x", code, want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("pipe reader did not exit after startup failure")
			}
			if _, err := os.Stat(filepath.Join(dir, "started")); !os.IsNotExist(err) {
				t.Fatal("target ran despite a startup failure")
			}
			// Rotation excludes other writers until all output is drained.
			file, err := os.OpenFile(c.Stdout, os.O_WRONLY|os.O_APPEND, 0600)
			if err != nil {
				t.Fatalf("stdout was not released: %v", err)
			}
			file.Close()
		})
	}
}
