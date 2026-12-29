package core

import (
	"crypto/sha256"
	"fmt"
	"runtime"

	"github.com/amorphobia/backrun/internal/i18n"
	"golang.org/x/sys/windows"
)

type busyError struct{}

func (busyError) Error() string { return i18n.Text().AppBusy }

var errBusy = busyError{}

// Cross-process guards exist only while commands are alive. The SID isolates
// accounts. A digest keeps even long registered names within the kernel limit.
func acquire(operation string, timeout uint32) (func(), error) {
	return acquireUntil(operation, timeout, 0)
}

// A controller may hold the retry mutex while waiting for the supervisor
// to exit. In that case the stop event must take precedence over the mutex.
func acquireUntil(operation string, timeout uint32, stop windows.Handle) (func(), error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("Global\\Backrun-%s-%x", user.User.Sid, sha256.Sum256([]byte(operation)))
	h, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(name))
	if err != nil && err != windows.ERROR_ALREADY_EXISTS {
		return nil, err
	}
	// A Windows mutex is owned by the waiting thread, not the goroutine.
	runtime.LockOSThread()
	var status uint32
	if stop == 0 {
		status, err = windows.WaitForSingleObject(h, timeout)
	} else {
		status, err = windows.WaitForMultipleObjects([]windows.Handle{stop, h}, false, timeout)
		if err == nil {
			switch status {
			case windows.WAIT_OBJECT_0:
				err = windows.ERROR_OPERATION_ABORTED
			case windows.WAIT_OBJECT_0 + 1, windows.WAIT_ABANDONED + 1:
				status--
			}
		}
	}
	if err != nil || (status != windows.WAIT_OBJECT_0 && status != windows.WAIT_ABANDONED) {
		windows.CloseHandle(h)
		runtime.UnlockOSThread()
		if err != nil {
			return nil, err
		}
		return nil, errBusy
	}
	return func() {
		windows.ReleaseMutex(h)
		windows.CloseHandle(h)
		runtime.UnlockOSThread()
	}, nil
}
