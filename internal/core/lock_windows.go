package core

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime"

	"golang.org/x/sys/windows"
)

// Cross-process guards exist only while commands are alive. The SID isolates
// accounts. A digest keeps even long registered names within the kernel limit.
func acquire(operation string, timeout uint32) (func(), error) {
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
	status, err := windows.WaitForSingleObject(h, timeout)
	if err != nil || (status != windows.WAIT_OBJECT_0 && status != windows.WAIT_ABANDONED) {
		windows.CloseHandle(h)
		runtime.UnlockOSThread()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("另一个 Backrun 实例正在处理此操作")
	}
	return func() {
		windows.ReleaseMutex(h)
		windows.CloseHandle(h)
		runtime.UnlockOSThread()
	}, nil
}
