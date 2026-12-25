// Package console manages Backrun's connection to the Windows console.
package console

import (
	"os"

	"golang.org/x/sys/windows"
)

// DetachLegacy releases the console allocated for the GUI or supervisor
// on systems that ignore the manifest's detached allocation policy.
func DetachLegacy() {
	_, _, build := windows.RtlGetNtVersionNumbers()
	detachForBuild(build)
}

func detachForBuild(build uint32) {
	const detachedPolicyBuild = 26100 // Windows 11 24H2 and Windows Server 2025
	if build < detachedPolicyBuild {
		// Best effort. Never hide the window of a shared shell.
		windows.NewLazySystemDLL("kernel32.dll").NewProc("FreeConsole").Call()
	}
}

func inherited(id uint32) windows.Handle {
	h, err := windows.GetStdHandle(id)
	if err != nil || h == 0 || h == windows.InvalidHandle {
		return 0
	}
	if _, err := windows.GetFileType(h); err != nil {
		return 0
	}
	return h
}

// Attach borrows the parent's console only when a CLI output is missing.
// A detached process can inherit redirections without having a console.
func Attach() {
	out, errOut := inherited(windows.STD_OUTPUT_HANDLE), inherited(windows.STD_ERROR_HANDLE)
	if out != 0 && errOut != 0 {
		return
	}
	in := inherited(windows.STD_INPUT_HANDLE)
	const parent = 0xffffffff // ATTACH_PARENT_PROCESS
	windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole").Call(parent)

	// AttachConsole may replace all three OS handles. Keep Go's existing
	// *os.File owners for inherited handles, and restore their OS bindings.
	connect(windows.STD_INPUT_HANDLE, in, &os.Stdin, "CONIN$")
	connect(windows.STD_OUTPUT_HANDLE, out, &os.Stdout, "CONOUT$")
	connect(windows.STD_ERROR_HANDLE, errOut, &os.Stderr, "CONOUT$")
}

func connect(id uint32, h windows.Handle, stream **os.File, device string) {
	if h != 0 {
		_ = windows.SetStdHandle(id, h)
		return
	}
	// STARTF_USESTDHANDLES can leave a stream unset even after attachment.
	// Open with read access so Go can detect console mode and write Unicode.
	if f, err := os.OpenFile(device, os.O_RDWR, 0); err == nil {
		*stream = f
		_ = windows.SetStdHandle(id, windows.Handle(f.Fd()))
	}
}
