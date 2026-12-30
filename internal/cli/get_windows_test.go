package cli

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
)

func TestGet(t *testing.T) {
	c := config.Config{Executable: "C:\\bin\\app.exe", Arguments: []string{"private"}}
	check := func(key, want string) {
		t.Helper()
		var out bytes.Buffer
		if err := get(&out, c, key); err != nil || out.String() != want {
			t.Fatalf("get %q = %q, %v, want %q", key, out.String(), err, want)
		}
	}
	check("", "")
	check("executable", "C:\\bin\\app.exe\n")
	check("arguments", "private\n")
	c.Arguments = []string{"", "two words", "--help", "中文"}
	check("arguments", `"" "two words" --help 中文`+"\n")
	check("restart", "never\n")
	check("log-timestamp", "off\n")
	check("log-rotate", "off\n")
	check("log-rotate-size", "50MiB\n")
	check("log-rotate-interval", "off\n")
	check("log-rotate-keep", "0\n")
	check("restart-max-delay", "\n")
	check("restart-limit", "0\n")
	check("restart-reset-after", "1m\n")
	check("stop-method", "auto\n")
	check("stop-timeout", "10s\n")
	check("description", "\n")
	check("autostart-delay", "0s\n")
	c.AutostartDelay = 90 * time.Second
	check("autostart-delay", "1m30s\n")
	check("", "autostart-delay\t1m30s\n")
	c.Description = "本地服务"
	c.Autostart = true
	c.WorkingDirectory = "D:\\work dir"
	c.Stdin, c.Stdout, c.Stderr = "D:\\in", "D:\\out", "D:\\err"
	c.LogTimestamp, c.LogRotate, c.LogRotateSize, c.LogRotateInterval, c.LogRotateKeep = "both", "online", "0", "hourly", "7"
	c.Restart, c.RestartDelay = "on-failure", "1500ms"
	c.RestartMaxDelay, c.RestartLimit, c.RestartResetAfter = "30s", "3", "90s"
	c.StopMethod, c.StopTimeout = "wm-close", "2000ms"
	check("", "description\t本地服务\nautostart\ttrue\nautostart-delay\t1m30s\nworking-directory\tD:\\work dir\n"+
		"stdin\tD:\\in\nstdout\tD:\\out\nstderr\tD:\\err\n"+
		"log-timestamp\tboth\nlog-rotate\tonline\nlog-rotate-size\t0\nlog-rotate-interval\thourly\nlog-rotate-keep\t7\n"+
		"restart\ton-failure\nrestart-delay\t1500ms\n"+
		"restart-max-delay\t30s\nrestart-limit\t3\nrestart-reset-after\t90s\nstop-method\twm-close\nstop-timeout\t2000ms\n")
	check("restart-delay", "1500ms\n")

	c = config.Config{Executable: c.Executable, Description: "一\n二\t三", Restart: "never", RestartDelay: "1s"}
	check("arguments", "\n")
	check("", "description\t\"一\\n二\\t三\"\nrestart-delay\t1s\n")
	check("description", "一\n二\t三\n")
}

func TestGetWriteError(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	r.Close()
	for _, key := range []string{"", "autostart", "executable", "arguments"} {
		if err := get(w, config.Config{Autostart: true}, key); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("get %q on closed pipe returned %v", key, err)
		}
	}
}
