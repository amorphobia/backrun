package logfile

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/amorphobia/backrun/internal/i18n"
	"golang.org/x/sys/windows"
)

var (
	enumHandlers   = shell32.NewProc("SHAssocEnumHandlers")
	createItem     = shell32.NewProc("SHCreateItemFromParsingName")
	iidShellItem   = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
	bhidDataObject = windows.GUID{Data1: 0xb8c0bd9f, Data2: 0xed24, Data3: 0x455c, Data4: [8]byte{0x83, 0xe6, 0xd5, 0x39, 0x0c, 0x4f, 0xe8, 0xc4}}
	iidDataObject  = windows.GUID{Data1: 0x0000010e, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
)

// Application is a value, not an apartment-bound COM pointer. Re-resolve
// the handler when the user chooses it, even if the menu thread has changed.
type Application struct {
	Name          string
	id, extension string
	// Only the default editor carries its registered activation method.
	direct bool
	class  string
}

// IconPath identifies a Shell item, never the user's output file.
func (a Application) IconPath() string {
	if filepath.IsAbs(a.id) {
		return a.id
	}
	if strings.Contains(a.id, "!") {
		return `shell:AppsFolder\` + a.id
	}
	return ""
}

// IUnknown occupies slots 0 to 2. All the Shell interfaces used below
// inherit it and are released before leaving the current apartment.
type shellObject struct{ vtable *[10]uintptr }

func (o *shellObject) release() {
	syscall.SyscallN(o.vtable[2], uintptr(unsafe.Pointer(o)))
}

func (o *shellObject) text(slot int) string {
	var s *uint16
	hr, _, _ := syscall.SyscallN(o.vtable[slot], uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(&s)))
	if s == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(s))
	if int32(hr) < 0 {
		return ""
	}
	return windows.UTF16PtrToString(s)
}

// visit can stop enumeration by returning true. The handler is borrowed.
func handlers(ext string, visit func(Application, *shellObject) bool) error {
	typ, err := windows.UTF16PtrFromString(ext)
	if err != nil {
		return err
	}
	const recommended = 1
	var enum *shellObject
	hr, _, _ := enumHandlers.Call(uintptr(unsafe.Pointer(typ)), recommended, uintptr(unsafe.Pointer(&enum)))
	if err := result(i18n.Text().AppQueryApps, hr); err != nil {
		return err
	}
	if enum == nil {
		return nil
	}
	defer enum.release()
	for {
		var h *shellObject
		var count uint32
		// IEnumAssocHandlers::Next
		hr, _, _ = syscall.SyscallN(enum.vtable[3], uintptr(unsafe.Pointer(enum)), 1, uintptr(unsafe.Pointer(&h)), uintptr(unsafe.Pointer(&count)))
		if err := result(i18n.Text().AppReadApps, hr); err != nil {
			return err
		}
		if count == 0 || h == nil {
			return nil
		}
		// IAssocHandler::GetName, GetUIName
		app := Application{id: h.text(3), Name: h.text(4), extension: ext}
		done := app.id != "" && app.Name != "" && visit(app, h)
		h.release()
		if done {
			return nil
		}
	}
}

func Applications(path string) ([]Application, error) {
	var apps []Application
	err := withShell(func() error {
		seen := make(map[string]bool)
		add := func(app Application, _ *shellObject) bool {
			id := strings.ToLower(app.id)
			if !seen[id] {
				apps = append(apps, app)
				seen[id] = true
			}
			return false
		}
		var err error
		if ext := filepath.Ext(path); len(ext) > 1 && !strings.EqualFold(ext, ".txt") {
			err = handlers(ext, add)
		}
		err = errors.Join(err, handlers(".txt", add))
		if len(apps) > 0 {
			return nil
		}
		return err
	})
	return apps, err
}

func (a Application) Open(owner uintptr, path string) error {
	if err := checkFile(path); err != nil {
		return err
	}
	if a.direct || a.class != "" {
		return a.openDefault(owner, path)
	}
	return withShell(func() error {
		openErr := fmt.Errorf(i18n.Text().AppAppsChanged, a.Name)
		err := handlers(a.extension, func(current Application, h *shellObject) bool {
			if !strings.EqualFold(current.id, a.id) {
				return false
			}
			openErr = invoke(h, path)
			return true
		})
		if err != nil {
			return err
		}
		return openErr
	})
}

// Let the registered application handle its own activation, including
// packaged apps. Never treat a handler's display name as a command line.
func invoke(h *shellObject, path string) error {
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	var item, data *shellObject
	hr, _, _ := createItem.Call(uintptr(unsafe.Pointer(file)), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item)))
	if err := result(i18n.Text().AppLocateLog, hr); err != nil {
		return err
	}
	defer item.release()
	// IShellItem::BindToHandler(BHID_DataObject, IID_IDataObject)
	hr, _, _ = syscall.SyscallN(item.vtable[3], uintptr(unsafe.Pointer(item)), 0, uintptr(unsafe.Pointer(&bhidDataObject)), uintptr(unsafe.Pointer(&iidDataObject)), uintptr(unsafe.Pointer(&data)))
	if err := result(i18n.Text().AppPrepareOpen, hr); err != nil {
		return err
	}
	defer data.release()
	// IAssocHandler::Invoke
	hr, _, _ = syscall.SyscallN(h.vtable[8], uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(data)))
	return result(i18n.Text().AppOpenSelected, hr)
}
