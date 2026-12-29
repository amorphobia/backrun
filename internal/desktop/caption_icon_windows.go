package desktop

import (
	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	iconUser32             = windows.NewLazySystemDLL("user32.dll")
	getDpiForWindow        = iconUser32.NewProc("GetDpiForWindow")
	getSystemMetricsForDpi = iconUser32.NewProc("GetSystemMetricsForDpi")
	loadImage              = iconUser32.NewProc("LoadImageW")
	sendMessage            = iconUser32.NewProc("SendMessageW")
	destroyIcon            = iconUser32.NewProc("DestroyIcon")
)

// MyGo registers the same large icon for both window class icons. Remove this
// file and the OnWindowCreated registration once MyGo uses the small resource.
func setCaptionIcon(w *mygo.Window) {
	var module windows.Handle
	if windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &module) != nil {
		return
	}
	hwnd := w.NativeHandle()
	var icon, dpi uintptr
	update := func() {
		current, _, _ := getDpiForWindow.Call(hwnd)
		if current == 0 || current == dpi {
			return
		}
		// Remember failed lookups too, so builds without resources don't
		// retry on every move. WM_SETICON may also trigger another resize.
		dpi = current
		next := loadCaptionIcon(module, dpi)
		if next == 0 {
			return
		}
		old := icon
		icon = next
		const wmSetIcon, iconSmall = 0x0080, 0
		sendMessage.Call(hwnd, wmSetIcon, iconSmall, icon)
		if old != 0 {
			destroyIcon.Call(old)
		}
	}
	update()
	// MyGo repositions the window on WM_DPICHANGED.
	w.OnMove(update)
	w.OnResize(update)
	w.OnClosed(func() {
		if icon != 0 {
			destroyIcon.Call(icon)
		}
	})
}

func loadCaptionIcon(module windows.Handle, dpi uintptr) uintptr {
	const smCxSmIcon, smCySmIcon = 49, 50
	cx, _, _ := getSystemMetricsForDpi.Call(smCxSmIcon, dpi)
	cy, _, _ := getSystemMetricsForDpi.Call(smCySmIcon, dpi)
	if cx == 0 || cy == 0 {
		return 0
	}
	// LR_SHARED can reuse a cached icon for a different size.
	const iconGroup, imageIcon = 1, 1
	icon, _, _ := loadImage.Call(uintptr(module), iconGroup, imageIcon, cx, cy, 0)
	return icon
}
