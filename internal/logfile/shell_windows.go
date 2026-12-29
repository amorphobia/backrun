package logfile

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/winargs"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	shell32             = windows.NewLazySystemDLL("shell32.dll")
	shellExecuteEx      = shell32.NewProc("ShellExecuteExW")
	openWithDialog      = shell32.NewProc("SHOpenWithDialog")
	parseDisplayName    = shell32.NewProc("SHParseDisplayName")
	openFolderAndSelect = shell32.NewProc("SHOpenFolderAndSelectItems")
	assocQueryString    = windows.NewLazySystemDLL("shlwapi.dll").NewProc("AssocQueryStringW")
)

// Keep COM initialization, use and release on the same apartment thread.
func withShell(f func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	if err != nil && !errors.Is(err, syscall.Errno(windows.S_FALSE)) {
		return fmt.Errorf(i18n.Text().AppShellInit, err)
	}
	defer windows.CoUninitialize()
	return f()
}

func result(op string, hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf(i18n.Text().AppShellResult, op, uint32(hr))
	}
	return nil
}

// Always resolve .txt: launching by the output file's extension could
// execute the file itself, and .err/.out often have no association.
const (
	assocCommand         = 1
	assocExecutable      = 2
	assocFriendlyAppName = 4
	assocProgID          = 20
	assocAppID           = 21
)

func textAssociation(kind uintptr) (string, error) {
	ext, _ := windows.UTF16PtrFromString(".txt")
	buf := make([]uint16, 260)
	for {
		size := uint32(len(buf))
		hr, _, _ := assocQueryString.Call(0, kind, uintptr(unsafe.Pointer(ext)), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if hr == 1 && size > uint32(len(buf)) && size <= 32768 {
			buf = make([]uint16, size)
			continue
		}
		if uint32(hr) == 0x80070483 {
			return "", nil
		} // ERROR_NO_ASSOCIATION
		if err := result(i18n.Text().AppQueryEditor, hr); err != nil {
			return "", err
		}
		if hr != 0 || size > uint32(len(buf)) {
			return "", errors.New(i18n.Text().AppAssociationTooLong)
		}
		return windows.UTF16ToString(buf), nil
	}
}

// DefaultApplication reads the current user's .txt association without
// enumerating the Open With list. The displayed icon and action share this value.
func DefaultApplication() (Application, error) {
	var app Application
	err := withShell(func() error {
		class, err := textAssociation(assocProgID)
		if err != nil {
			return err
		}
		if class == "" || strings.EqualFold(class, "Unknown") {
			dir, err := windows.GetSystemDirectory()
			if err != nil {
				return err
			}
			app = Application{Name: i18n.Text().AppNotepad, id: filepath.Join(dir, "notepad.exe"), direct: true}
			return nil
		}
		exe, _ := textAssociation(assocExecutable)
		name, _ := textAssociation(assocFriendlyAppName)
		command, _ := textAssociation(assocCommand)
		app = Application{Name: name, id: exe, class: class}
		if strings.HasPrefix(strings.ToLower(class), "appx") {
			if id, _ := textAssociation(assocAppID); strings.Contains(id, "!") {
				app.id = id
			}
		} else {
			app.direct = plainEditor(exe, command)
		}
		if app.Name == "" {
			app.Name = i18n.Text().AppDefaultEditor
			if filepath.IsAbs(exe) {
				app.Name = filepath.Base(exe)
			}
		}
		return nil
	})
	return app, err
}

// A registered command of the form "editor.exe" "%1" needs just two
// arguments. Never evaluate a command template or substitute into one.
// Delegate packaged apps and more complex verb registrations to the Shell.
func plainEditor(exe, command string) bool {
	if !filepath.IsAbs(exe) || !strings.EqualFold(filepath.Ext(exe), ".exe") {
		return false
	}
	args, err := winargs.Parse(command)
	return err == nil && len(args) == 2 && strings.EqualFold(args[0], exe) && (args[1] == "%1" || strings.EqualFold(args[1], "%L"))
}

type shellExecuteInfo struct {
	Size, Mask                        uint32
	Window                            uintptr
	Verb, File, Parameters, Directory *uint16
	Show                              int32
	Instance, IDList                  uintptr
	Class                             *uint16
	Key                               uintptr
	HotKey                            uint32
	Icon, Process                     uintptr
}

func OpenDefault(owner uintptr, path string) error {
	app, err := DefaultApplication()
	if err != nil {
		return err
	}
	return app.Open(owner, path)
}

func (a Application) openDefault(owner uintptr, path string) error {
	if a.direct {
		cmd := exec.Command(a.id, path)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf(i18n.Text().AppOpenLog, a.Name, err)
		}
		return cmd.Process.Release()
	}
	err := withShell(func() error {
		// A ProgID such as Applications\sublime_text.exe is a registry
		// path. Supply the actual key instead of relying on class-name lookup.
		key, err := registry.OpenKey(registry.CLASSES_ROOT, a.class, registry.READ)
		if err != nil {
			return err
		}
		defer key.Close()
		file, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		const (
			classKey = 0x00000003
			noAsync  = 0x00000100
			noUI     = 0x00000400
		)
		info := shellExecuteInfo{Mask: classKey | noAsync | noUI, Window: owner, File: file, Key: uintptr(key), Show: windows.SW_SHOWNORMAL}
		info.Size = uint32(unsafe.Sizeof(info))
		ok, _, last := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
		if ok == 0 {
			return last
		}
		return nil
	})
	if err != nil && !errors.Is(err, windows.ERROR_CANCELLED) {
		return fmt.Errorf(i18n.Text().AppOpenLog, a.Name, err)
	}
	return nil
}

func Choose(owner uintptr, path string) error {
	if err := checkFile(path); err != nil {
		return err
	}
	return withShell(func() error {
		file, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		// OPENASINFO: open once without requesting a change of association.
		const oaifExec = 4
		info := struct {
			File, Class *uint16
			Flags       uint32
		}{File: file, Flags: oaifExec}
		hr, _, _ := openWithDialog.Call(owner, uintptr(unsafe.Pointer(&info)))
		if uint32(hr) == 0x800704C7 {
			return nil
		} // HRESULT_FROM_WIN32(ERROR_CANCELLED)
		return result(i18n.Text().AppChooseApp, hr)
	})
}

func Reveal(_ uintptr, path string) error {
	if err := checkFile(path); err != nil {
		return err
	}
	return withShell(func() error {
		file, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		var pidl unsafe.Pointer
		hr, _, _ := parseDisplayName.Call(uintptr(unsafe.Pointer(file)), 0, uintptr(unsafe.Pointer(&pidl)), 0, 0)
		if err := result(i18n.Text().AppLocateLog, hr); err != nil {
			return err
		}
		defer windows.CoTaskMemFree(pidl)
		hr, _, _ = openFolderAndSelect.Call(uintptr(pidl), 0, 0, 0)
		return result(i18n.Text().AppOpenFolder, hr)
	})
}
