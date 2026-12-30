package supervisor

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"golang.org/x/sys/windows"
)

func helper(t *testing.T, dir, action string, args ...string) config.Config {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return config.Config{
		Executable: exe, WorkingDirectory: dir,
		Arguments: append([]string{"-test.run=^TestSupervisorChild$", "--", action}, args...),
	}
}

func command(c config.Config) *exec.Cmd {
	cmd := exec.Command(c.Executable, c.Arguments...)
	cmd.Dir = c.WorkingDirectory
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

// Run this same test binary in the real Windows Job. No scheduler, user
// program, event source or console window is needed for these tests.
func TestSupervisorChild(t *testing.T) {
	if len(os.Args) < 4 || os.Args[2] != "--" {
		return
	}
	args := os.Args[4:]
	switch os.Args[3] {
	case "streams":
		io.Copy(os.Stdout, os.Stdin)
		io.WriteString(os.Stdout, "out")
		io.WriteString(os.Stderr, "err")
	case "stream-types":
		for _, file := range []*os.File{os.Stdout, os.Stderr} {
			kind, err := windows.GetFileType(windows.Handle(file.Fd()))
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case windows.FILE_TYPE_DISK:
				io.WriteString(file, "disk")
			case windows.FILE_TYPE_PIPE:
				io.WriteString(file, "pipe")
			default:
				t.Fatalf("unexpected output handle type %d", kind)
			}
		}
	case "handoff-streams":
		child := command(helper(t, ".", "streams"))
		child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
	case "argv":
		json.NewEncoder(os.Stdout).Encode(args)
	case "environment":
		values := make(map[string]string)
		for _, name := range args {
			if !strings.HasPrefix(name, "BACKRUN_TEST_") {
				t.Fatal("unexpected test variable")
			}
			if value, ok := os.LookupEnv(name); ok {
				values[name] = value
			}
		}
		json.NewEncoder(os.Stdout).Encode(values)
	case "handoff", "handoff-success":
		child := command(helper(t, ".", "successor", args[0]))
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		if os.Args[3] == "handoff" {
			os.Exit(23)
		}
	case "successor":
		os.WriteFile("pid", []byte(strconv.Itoa(os.Getpid())), 0600)
		delay, _ := time.ParseDuration(args[0])
		time.Sleep(delay)
		os.WriteFile("done", []byte("1"), 0600)
	case "supervise":
		c := helper(t, ".", "handoff", "10s")
		log := &events{write: func(id uint32, msg eventlog.Message) error {
			_, err := fmt.Fprintln(os.Stderr, msg.Text(id))
			return err
		}}
		os.Exit(int(run(c, log, nil, allowRetry)))
	case "retry":
		if len(args) > 0 && args[0] == "environment" {
			io.WriteString(os.Stdout, os.Getenv("BACKRUN_TEST_ATTEMPT"))
		} else {
			io.WriteString(os.Stdout, "round")
		}
		if _, err := os.Stat("started"); os.IsNotExist(err) {
			if err := os.WriteFile("started", []byte("1"), 0600); err == nil {
				os.Exit(23)
			}
		}
	case "mark":
		os.WriteFile("started", []byte("1"), 0600)
	default:
		t.Fatal("unknown helper action")
	}
	os.Exit(0)
}

func discardEvents() *events {
	return &events{write: func(uint32, eventlog.Message) error { return windows.ERROR_ACCESS_DENIED }}
}

func allowRetry(windows.Handle) (func(), error) { return nil, nil }

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func once(t *testing.T, c config.Config, want uint32) {
	t.Helper()
	env, err := taskEnvironment(c.Environment)
	if err != nil {
		t.Fatal(err)
	}
	code, f := runOnce(c, env, discardEvents(), &attempt{})
	if f != nil {
		t.Fatalf("%s failed: %v", f.stage, f.err)
	}
	if code != want {
		t.Fatalf("exit %d, want %d", code, want)
	}
}

func TestStreams(t *testing.T) {
	dir := t.TempDir()
	c := helper(t, dir, "streams")
	once(t, c, 0)
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("unexpected files %v, error %v", files, err)
	}
	c.Stdout = filepath.Join(dir, "中文 输出")
	once(t, c, 0)
	c.Stdin, c.Stderr = filepath.Join(dir, "in"), filepath.Join(dir, "err")
	const raw = "\x00\xff\x80\r\n"
	if err := os.WriteFile(c.Stdin, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	once(t, c, 0)
	if read(t, c.Stdout) != "out"+raw+"out" || read(t, c.Stderr) != "err" {
		t.Fatal("separate streams lost bytes or existing content")
	}
	c.Stdin, c.Stdout = "", c.Stderr
	once(t, c, 0)
	if got := read(t, c.Stdout); got != "errouterr" {
		t.Fatalf("merged output %q", got)
	}
}

func TestArguments(t *testing.T) {
	dir := t.TempDir()
	want := []string{"", "a b", "a\"b", "a b\\", "&", "<", "中文"}
	c := helper(t, dir, "argv", want...)
	c.Stdout = filepath.Join(dir, "args")
	once(t, c, 0)
	var got []string
	if err := json.Unmarshal([]byte(read(t, c.Stdout)), &got); err != nil || !slices.Equal(got, want) {
		t.Fatalf("arguments %q, error %v", got, err)
	}
}

func TestHandoff(t *testing.T) {
	dir := t.TempDir()
	c := helper(t, dir, "handoff", "200ms")
	once(t, c, 23)
	if read(t, filepath.Join(dir, "done")) != "1" {
		t.Fatal("did not wait for successor")
	}
}

func TestKillSupervisorClosesJob(t *testing.T) {
	dir := t.TempDir()
	cmd := command(helper(t, dir, "supervise"))
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	defer func() {
		_ = cmd.Process.Kill()
		<-done
	}()
	var pid uint64
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		b, err := os.ReadFile(filepath.Join(dir, "pid"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if pid, _ = strconv.ParseUint(string(b), 10, 32); pid != 0 {
			break
		}
		select {
		case <-done:
			t.Fatalf("supervisor exited before successor was ready: %v", cmd.ProcessState)
		case <-time.After(20 * time.Millisecond):
		}
	}
	if pid == 0 {
		t.Fatal("successor did not report its PID within 5s")
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if state, err := windows.WaitForSingleObject(h, 3000); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("successor survived supervisor, wait=%d, error %v", state, err)
	}
}

func TestRejectedJobCannotRun(t *testing.T) {
	dir := t.TempDir()
	c := helper(t, dir, "mark")
	var std streams
	defer std.close()
	if f := std.prepare(c); f != nil {
		t.Fatal(f.err)
	}
	if p, f := launch(c, std, windows.InvalidHandle, nil, nil); f == nil {
		windows.TerminateProcess(p, 1)
		windows.CloseHandle(p)
		t.Fatal("process created with invalid Job")
	}
	if _, err := os.Stat(filepath.Join(dir, "started")); !os.IsNotExist(err) {
		t.Fatal("unmanaged process ran")
	}
}

func TestPolicy(t *testing.T) {
	for _, tc := range []struct {
		policy           string
		success, failure bool
	}{
		{"never", false, false},
		{"on-failure", false, true},
		{"always", true, true},
	} {
		if shouldRestart(tc.policy, 0) != tc.success || shouldRestart(tc.policy, 23) != tc.failure {
			t.Errorf("incorrect restart decision for %q", tc.policy)
		}
	}
}

func TestRetry(t *testing.T) {
	dir := t.TempDir()
	c := helper(t, dir, "retry")
	c.Stdout = filepath.Join(dir, "out")
	c.Restart, c.RestartDelay = "on-failure", "30ms"
	c.RestartLimit = "1"
	start := time.Now()
	if code := run(c, discardEvents(), nil, allowRetry); code != 0 || time.Since(start) < 30*time.Millisecond {
		t.Fatalf("retry exit %d after %s", code, time.Since(start))
	}
	if got := read(t, c.Stdout); got != "roundround" {
		t.Fatalf("unexpected attempts %q", got)
	}
}

func TestConsecutiveRetryDelay(t *testing.T) {
	c := config.Config{RestartDelay: "5s", RestartMaxDelay: "12s", RestartLimit: "3", RestartResetAfter: "1m"}
	start := time.Now()
	a := attempt{started: start}
	for i, expected := range []time.Duration{5 * time.Second, 10 * time.Second, 12 * time.Second, 0} {
		a.consecutive = uint64(i)
		delay, ok := a.nextDelay(c, start.Add(time.Minute-time.Nanosecond))
		if ok != (i < 3) || delay != expected {
			t.Fatalf("after %d automatic launches: delay %v, allowed %t", i, delay, ok)
		}
	}
	// The last permitted launch can still recover its full retry budget.
	if delay, ok := a.nextDelay(c, start.Add(time.Minute)); !ok || delay != 5*time.Second || a.consecutive != 0 {
		t.Fatalf("stable attempt did not reset: delay %v, allowed %t, count %d", delay, ok, a.consecutive)
	}
	c.RestartLimit, c.RestartMaxDelay = "", ""
	a.consecutive = 100
	if delay, ok := a.nextDelay(c, start.Add(time.Second)); !ok || delay != 5*time.Second {
		t.Fatalf("default unlimited fixed delay: %v, allowed %t", delay, ok)
	}
}

func TestRetryLimit(t *testing.T) {
	for _, tc := range []struct {
		policy, action string
		code           uint32
	}{
		{"always", "streams", 0},
		{"on-failure", "handoff", 23},
	} {
		t.Run(tc.policy, func(t *testing.T) {
			c := helper(t, t.TempDir(), tc.action, "1ms")
			c.Restart, c.RestartDelay, c.RestartLimit = tc.policy, "10ms", "1"
			c.RestartResetAfter = "1h"
			var retries, released, exhausted int
			log := &events{write: func(id uint32, m eventlog.Message) error {
				msg := m.Text(id)
				switch id {
				case eventlog.Restart:
					if !strings.Contains(msg, "10ms") || !strings.Contains(msg, "已连续重启 0 次") {
						t.Error(msg)
					}
				case eventlog.RestartLimit:
					exhausted++
					if !strings.Contains(msg, "上限 1 次") || !strings.Contains(msg, fmt.Sprintf("退出码 %d", tc.code)) {
						t.Error(msg)
					}
				}
				return windows.ERROR_ACCESS_DENIED
			}}
			code := run(c, log, nil, func(windows.Handle) (func(), error) {
				retries++
				if retries > 1 {
					return nil, windows.ERROR_TIMEOUT
				}
				return func() { released++ }, nil
			})
			if code != tc.code || retries != 1 || released != 1 || exhausted != 1 {
				t.Errorf("exit %d, retries %d, releases %d, exhausted events %d", code, retries, released, exhausted)
			}
		})
	}
}

func TestBlockedRetry(t *testing.T) {
	dir := t.TempDir()
	c := helper(t, dir, "retry")
	c.Stdout = filepath.Join(dir, "out")
	c.Restart, c.RestartDelay = "always", "1ms"
	code := run(c, discardEvents(), nil, func(windows.Handle) (func(), error) { return nil, windows.ERROR_TIMEOUT })
	if code != failureBase|eventlog.Config || read(t, c.Stdout) != "round" {
		t.Fatalf("retry guard ignored: %#x", code)
	}
}

func TestStartupFailuresDoNotRetry(t *testing.T) {
	dir := t.TempDir()
	c := helper(t, dir, "mark")
	c.Restart, c.RestartDelay = "always", "1ms"
	c.Stderr = dir
	if code := run(c, discardEvents(), nil, allowRetry); code != failureBase|eventlog.Stream {
		t.Fatalf("redirect failure code %#x", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "started")); !os.IsNotExist(err) {
		t.Fatal("target started with invalid redirect")
	}
	c.Executable, c.Stderr = filepath.Join(dir, "missing.exe"), ""
	if code := run(c, discardEvents(), nil, allowRetry); code != failureBase|eventlog.Process {
		t.Fatalf("process failure code %#x", code)
	}
}

func TestEvents(t *testing.T) {
	var messages []string
	log := &events{name: "测试", write: func(id uint32, m eventlog.Message) error {
		msg := m.Text(id)
		messages = append(messages, msg)
		return windows.ERROR_ACCESS_DENIED
	}}
	f := &failure{eventlog.Config, "config", fmt.Errorf("secret: %w", windows.ERROR_FILE_NOT_FOUND)}
	for range 2 {
		if got := log.fail(f); got != failureBase|eventlog.Config {
			t.Fatalf("log error replaced original failure %#x", got)
		}
	}
	if len(messages) != 1 || strings.Contains(messages[0], "secret") || !strings.Contains(messages[0], "[测试] 读取或校验任务配置 失败，Win32 2") {
		t.Fatalf("unexpected events %q", messages)
	}
}

func TestLifecycleEvents(t *testing.T) {
	for _, tc := range []struct {
		action string
		code   uint32
		ids    []uint32
	}{
		{"handoff-success", 0, []uint32{eventlog.Started, eventlog.Completed}},
		{"handoff", 23, []uint32{eventlog.Started, eventlog.Exit}},
		// The second Started event falls within the rate limit.
		{"retry", 0, []uint32{eventlog.Started, eventlog.Exit, eventlog.Restart, eventlog.Completed}},
		{"missing", failureBase | eventlog.Process, []uint32{eventlog.Process}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			dir := t.TempDir()
			c := helper(t, dir, tc.action, "100ms", "private-argument")
			c.Environment = []config.EnvVar{{Name: "BACKRUN_TEST_SECRET", Value: "private-value"}}
			if tc.action == "retry" {
				c.Restart, c.RestartDelay = "on-failure", "1ms"
			} else if tc.action == "missing" {
				c.Executable = filepath.Join(dir, "missing.exe")
			}
			var got []uint32
			log := &events{name: "测试", write: func(id uint32, m eventlog.Message) error {
				msg := m.Text(id)
				got = append(got, id)
				if !strings.HasPrefix(msg, "[测试] ") || strings.Contains(msg, "private-") ||
					strings.Contains(msg, dir) || strings.Contains(msg, c.Executable) {
					t.Errorf("unexpected event text %q", msg)
				}
				if id == eventlog.Completed && tc.action == "handoff-success" {
					if _, err := os.Stat(filepath.Join(dir, "done")); err != nil {
						t.Error("reported completion before the successor finished")
					}
				}
				return windows.ERROR_ACCESS_DENIED
			}}
			if code := run(c, log, nil, allowRetry); code != tc.code || !slices.Equal(got, tc.ids) {
				t.Errorf("exit %#x events %v, want %#x %v", code, got, tc.code, tc.ids)
			}
		})
	}
}

func TestRepeatedRunsReleaseHandles(t *testing.T) {
	count := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessHandleCount")
	handles := func() uint32 {
		var n uint32
		if rc, _, err := count.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n))); rc == 0 {
			t.Fatal(err)
		}
		return n
	}
	c := helper(t, t.TempDir(), "streams")
	once(t, c, 0)
	before := handles()
	for range 20 {
		once(t, c, 0)
	}
	after := handles()
	t.Logf("handles before and after 20 launches: %d -> %d", before, after)
	if after > before+4 {
		t.Fatal("unexpected handle growth")
	}
}
