package supervisor

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32              = windows.NewLazySystemDLL("kernel32.dll")
	isProcessInJob        = kernel32.NewProc("IsProcessInJob")
	attachConsole         = kernel32.NewProc("AttachConsole")
	freeConsole           = kernel32.NewProc("FreeConsole")
	consoleProcessList    = kernel32.NewProc("GetConsoleProcessList")
	setConsoleCtrlHandler = kernel32.NewProc("SetConsoleCtrlHandler")
	postMessage           = windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")
)

// Keep the process handles open throughout delivery. Job membership must
// still be checked after OpenProcess because a PID in the list can be stale.
type jobMembers map[uint32]windows.Handle

func membersOf(job windows.Handle) jobMembers {
	if job == 0 || job == windows.InvalidHandle {
		return nil
	}
	// JOBOBJECT_BASIC_PROCESS_ID_LIST starts with two DWORDs followed by
	// pointer-sized process IDs. A handoff can grow the list between calls.
	const header = 8 / int(unsafe.Sizeof(uintptr(0)))
	for range 3 {
		n, err := activeProcesses(job)
		if err != nil || n == 0 {
			return nil
		}
		buf := make([]uintptr, header+int(n)+4)
		var pin runtime.Pinner
		pin.Pin(&buf[0])
		err = windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList,
			uintptr(unsafe.Pointer(&buf[0])), uint32(len(buf))*uint32(unsafe.Sizeof(buf[0])), nil)
		pin.Unpin()
		if err == windows.ERROR_MORE_DATA {
			continue
		}
		if err != nil {
			return nil
		}
		counts := *(*[2]uint32)(unsafe.Pointer(&buf[0]))
		if counts[1] < counts[0] || int(counts[1]) > len(buf)-header {
			continue
		}
		members := make(jobMembers)
		for _, id := range buf[header : header+int(counts[1])] {
			pid := uint32(id)
			h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
			if err != nil {
				continue
			}
			var inJob int32
			ok, _, _ := isProcessInJob.Call(uintptr(h), uintptr(job), uintptr(unsafe.Pointer(&inJob)))
			if ok == 0 || inJob == 0 {
				windows.CloseHandle(h)
				continue
			}
			members[pid] = h
		}
		return members
	}
	return nil
}

func (m jobMembers) close() {
	for _, h := range m {
		windows.CloseHandle(h)
	}
}

func (m jobMembers) alive(pid uint32) bool {
	h, ok := m[pid]
	if !ok {
		return false
	}
	state, err := windows.WaitForSingleObject(h, 0)
	return err == nil && state == uint32(windows.WAIT_TIMEOUT)
}

// Only a stopping supervisor calls this. Never detach from an existing
// console: if already attached, AttachConsole fails and we send nothing.
func sendCtrlC(job windows.Handle) bool {
	members := membersOf(job)
	defer members.close()
	sent := make(map[uint32]bool)
	ids := make([]uint32, len(members)+1)
	for pid := range members {
		if sent[pid] || !members.alive(pid) {
			continue
		}
		if ok, _, _ := attachConsole.Call(uintptr(pid)); ok == 0 {
			continue
		}
		members.interrupt(pid, ids, sent)
		freeConsole.Call()
	}
	return len(sent) > 0
}

func (m jobMembers) interrupt(target uint32, ids []uint32, sent map[uint32]bool) {
	// Attachment resets control handlers. Ignore our own broadcast.
	if ok, _, _ := setConsoleCtrlHandler.Call(0, 1); ok == 0 {
		return
	}
	// CTRL_C_EVENT cannot be restricted to a PID or process group. Skip
	// shared consoles, incomplete lists and consoles already signalled.
	n, _, _ := consoleProcessList.Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	if n < 2 || n > uintptr(len(ids)) {
		return
	}
	self := windows.GetCurrentProcessId()
	var foundSelf, foundTarget bool
	for _, pid := range ids[:n] {
		if pid == self {
			foundSelf = true
			continue
		}
		if sent[pid] || !m.alive(pid) {
			return
		}
		if pid == target {
			foundTarget = true
		}
	}
	if foundSelf && foundTarget && windows.GenerateConsoleCtrlEvent(windows.CTRL_C_EVENT, 0) == nil {
		for _, pid := range ids[:n] {
			if pid != self {
				sent[pid] = true
			}
		}
	}
}

type closeRequest struct {
	members jobMembers
	sent    bool
}

// Register the callback once. Posting asynchronously avoids blocking on
// an unresponsive window and includes hidden top-level tray windows.
var closeJobWindow = windows.NewCallback(func(hwnd windows.HWND, req *closeRequest) uintptr {
	const wmClose = 0x0010
	var pid uint32
	if tid, _ := windows.GetWindowThreadProcessId(hwnd, &pid); tid != 0 && req.members.alive(pid) {
		if ok, _, _ := postMessage.Call(uintptr(hwnd), wmClose, 0, 0); ok != 0 {
			req.sent = true
		}
	}
	return 1
})

func sendWindowClose(job windows.Handle) bool {
	req := closeRequest{members: membersOf(job)}
	defer req.members.close()
	if len(req.members) != 0 {
		windows.EnumWindows(closeJobWindow, unsafe.Pointer(&req))
	}
	return req.sent
}
