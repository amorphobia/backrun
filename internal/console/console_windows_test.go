package console

import (
	"flag"
	"os"
	"os/exec"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestDetachLegacy(t *testing.T) {
	// FreeConsole affects the entire process. Give the probe its own hidden
	// console, even when the test runner has no console or redirects output.
	if flag.Arg(0) != "console-child" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestDetachLegacy$", "--", "console-child")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE, HideWindow: true}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("console probe: %v\n%s", err, out)
		}
		return
	}

	if _, err := windows.GetConsoleCP(); err != nil {
		t.Fatalf("missing initial console: %v", err)
	}
	detachForBuild(26100)
	if _, err := windows.GetConsoleCP(); err != nil {
		t.Fatalf("detached on a build supporting the manifest: %v", err)
	}
	detachForBuild(26099)
	if _, err := windows.GetConsoleCP(); err == nil {
		t.Fatal("still attached on a legacy build")
	}
}
