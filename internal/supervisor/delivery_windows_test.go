package supervisor

import (
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"golang.org/x/sys/windows"
)

func deliveryHelper(t *testing.T, dir, role string, args ...string) config.Config {
	c := helper(t, dir, role, args...)
	c.Arguments[0] = "-test.run=^TestDeliveryChild$"
	return c
}

// Only the detached controller may attach to another process's console.
// The parent test runner keeps its normal console and control handlers.
func TestDeliveryChild(t *testing.T) {
	if len(os.Args) < 4 || os.Args[2] != "--" {
		return
	}
	ready := func(name string) {
		if err := os.WriteFile(name, []byte("ready"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	switch os.Args[3] {
	case "controller":
		testCtrlC(t)
	case "auto-controller":
		testAutoStop(t)
	case "console":
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, os.Interrupt)
		ready("ready")
		select {
		case <-ch:
		case <-time.After(20 * time.Second):
			t.Fatal("no Ctrl+C")
		}
	case "outsider":
		pid, err := strconv.ParseUint(os.Args[4], 10, 32)
		if err != nil {
			t.Fatal(err)
		}
		if ok, _, err := attachConsole.Call(uintptr(pid)); ok == 0 {
			t.Fatal(err)
		}
		ready("attached")
		time.Sleep(20 * time.Second)
	case "window", "mixed", "window-only":
		// Bound the hidden fixture's lifetime even if its controller crashes.
		defer time.AfterFunc(20*time.Second, func() { os.Exit(2) }).Stop()
		var interrupts chan os.Signal
		if os.Args[3] == "window-only" {
			if ok, _, err := freeConsole.Call(); ok == 0 {
				t.Fatal(err)
			}
		}
		if os.Args[3] == "mixed" {
			// Acknowledge Ctrl+C without exiting. Only WM_CLOSE ends the app.
			interrupts = make(chan os.Signal, 1)
			signal.Notify(interrupts, os.Interrupt)
		}
		runtime.LockOSThread()
		user32 := windows.NewLazySystemDLL("user32.dll")
		class := windows.StringToUTF16Ptr("STATIC")
		// Create a private, invisible top-level window without WS_VISIBLE.
		hwnd, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0,
			0, 0, 0, 0, 0, 0, 0, 0, 0)
		if hwnd == 0 {
			t.Fatal(err)
		}
		defer user32.NewProc("DestroyWindow").Call(hwnd)
		ready("ready")
		var msg [8]uintptr
		if r, _, err := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), hwnd, 0x10, 0x10); int32(r) <= 0 {
			t.Fatalf("GetMessageW(WM_CLOSE): %d, %v", r, err)
		}
		if interrupts != nil {
			select {
			case <-interrupts:
			default:
				t.Fatal("WM_CLOSE arrived before Ctrl+C")
			}
			// Record receipt separately from process teardown (including -race).
			if err := os.WriteFile("closed", []byte(windows.DurationSinceBoot().String()), 0600); err != nil {
				t.Fatal(err)
			}
		}
	default:
		t.Fatal("unexpected helper role")
	}
}

func waitDeliveryFile(t *testing.T, dir, file string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("waiting for %s timed out", file)
}

func deliveryTarget(t *testing.T, dir, role string) (windows.Handle, windows.Handle) {
	t.Helper()
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CloseHandle(job) })
	c := deliveryHelper(t, dir, role)
	var std streams
	defer std.close()
	if f := std.prepare(c); f != nil {
		t.Fatal(f.err)
	}
	process, f := launch(c, std, job, nil, &attempt{})
	if f != nil {
		t.Fatal(f.err)
	}
	t.Cleanup(func() {
		windows.TerminateProcess(process, 1)
		windows.WaitForSingleObject(process, 3000)
		windows.CloseHandle(process)
	})
	waitDeliveryFile(t, dir, "ready")
	return job, process
}

func expectDelivered(t *testing.T, process windows.Handle) {
	t.Helper()
	if state, err := windows.WaitForSingleObject(process, 5000); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("process did not handle request: %d, %v", state, err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(process, &code); err != nil || code != 0 {
		t.Fatal(code, err)
	}
}

func deliveryController(t *testing.T, role string) {
	t.Helper()
	cmd := command(deliveryHelper(t, t.TempDir(), role))
	cmd.SysProcAttr.CreationFlags = windows.DETACHED_PROCESS
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated controller: %v, %s", err, out)
	}
}

func TestSendCtrlC(t *testing.T) { deliveryController(t, "controller") }

func TestAutoStopStages(t *testing.T) { deliveryController(t, "auto-controller") }

func TestAutoSkipsMissingConsole(t *testing.T) {
	job, process := deliveryTarget(t, t.TempDir(), "window-only")
	var event uint32
	log := &events{write: func(id uint32, _ eventlog.Message) error { event = id; return nil }}
	var a attempt
	start := time.Now()
	if f := a.stopJob(job, config.Config{}, log); f != nil {
		t.Fatal(f.stage, f.err)
	}
	expectDelivered(t, process)
	if time.Since(start) >= 5*time.Second || event != eventlog.GracefulStop {
		t.Fatalf("window-only stop took %s, event %d", time.Since(start), event)
	}
}

func testAutoStop(t *testing.T) {
	dir := t.TempDir()
	job, process := deliveryTarget(t, dir, "mixed")
	var event uint32
	log := &events{write: func(id uint32, message eventlog.Message) error {
		t.Log(message.Text(id))
		event = id
		return nil
	}}
	c := config.Config{StopTimeout: "4s"}
	var a attempt
	start := windows.DurationSinceBoot()
	if f := a.stopJob(job, c, log); f != nil {
		t.Fatal(f.stage, f.err)
	}
	expectDelivered(t, process)
	if !a.stopped || event != eventlog.GracefulStop {
		t.Fatalf("stopped=%t, event=%d", a.stopped, event)
	}
	closed, err := time.ParseDuration(read(t, filepath.Join(dir, "closed")))
	if err != nil {
		t.Fatal(err)
	}
	half := c.StopDelay() / 2
	if elapsed := closed - start; elapsed < half-100*time.Millisecond || elapsed > half+time.Second {
		t.Fatalf("WM_CLOSE after %s, expected about %s", elapsed, half)
	}
}

func testCtrlC(t *testing.T) {
	dir := t.TempDir()
	job, process := deliveryTarget(t, dir, "console")
	pid, err := windows.GetProcessId(process)
	if err != nil {
		t.Fatal(err)
	}
	// Even one process outside the Job must prevent a console broadcast.
	other := command(deliveryHelper(t, dir, "outsider", strconv.FormatUint(uint64(pid), 10)))
	other.SysProcAttr.CreationFlags = windows.DETACHED_PROCESS
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer other.Process.Kill()
	waitDeliveryFile(t, dir, "attached")
	if sendCtrlC(job) {
		t.Fatal("sent Ctrl+C to a shared console")
	}
	if err := other.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = other.Wait()
	if !sendCtrlC(job) {
		t.Fatal("could not signal the private console")
	}
	expectDelivered(t, process)
}

func TestSendWindowClose(t *testing.T) {
	job, process := deliveryTarget(t, t.TempDir(), "window")
	otherJob, other := deliveryTarget(t, t.TempDir(), "window")
	if !sendWindowClose(job) {
		t.Fatal("no target window")
	}
	expectDelivered(t, process)
	if state, err := windows.WaitForSingleObject(other, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("closed a window outside the Job")
	}
	if !sendWindowClose(otherJob) {
		t.Fatal("no remaining window")
	}
	expectDelivered(t, other)
}
