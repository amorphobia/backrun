package instance

import (
	"fmt"
	"time"

	"golang.org/x/sys/windows"
)

// Manual-reset events belong to one supervisor, never to its successor.
// A stop remains observable across a process exit, backoff or retry-lock wait.
func signalName(key *uint16, s *snapshot, action string) *uint16 {
	return windows.StringToUTF16Ptr(fmt.Sprintf("%s-%d-%d-%s", windows.UTF16PtrToString(key), s.SupervisorPID, s.Created, action))
}

func newSignal(attr *windows.SecurityAttributes, key *uint16, s *snapshot, action string) windows.Handle {
	h, err := windows.CreateEvent(attr, 1, 0, signalName(key, s, action))
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return 0
	}
	return h
}

func (p *Publisher) StopHandle() windows.Handle {
	if p == nil {
		return 0
	}
	return p.stop
}

func (p *Publisher) Stopping() {
	if p != nil {
		p.data.Phase = Stopping
		p.data.NextRestartAt, p.data.RestartDelay = nil, ""
		p.send()
	}
}

// Windows reserves INFINITE for unbounded waits. Split long durations and
// round sub-millisecond remainders up instead of wrapping the DWORD timeout.
func waitSignal(h windows.Handle, delay time.Duration) bool {
	if h == 0 {
		time.Sleep(delay)
		return false
	}
	return waitAny([]windows.Handle{h}, delay) == windows.WAIT_OBJECT_0
}

func waitAny(handles []windows.Handle, delay time.Duration) uint32 {
	end := time.Now().Add(delay)
	for {
		ms := min(max(delay, 0), 24*time.Hour)
		status, err := windows.WaitForMultipleObjects(handles, false, uint32((ms+time.Millisecond-1)/time.Millisecond))
		if err != nil {
			return windows.WAIT_FAILED
		}
		if status != uint32(windows.WAIT_TIMEOUT) {
			return status
		}
		delay = time.Until(end)
		if delay <= 0 {
			return status
		}
	}
}

func (p *Publisher) WaitStop(delay time.Duration) bool {
	return waitSignal(p.StopHandle(), delay)
}

func (p *Publisher) WaitForce(delay time.Duration) bool {
	if p == nil {
		time.Sleep(delay)
		return false
	}
	return waitSignal(p.force, delay)
}

// RequestStop waits on the exact process which published the current snapshot.
// Escalation is only allowed while that process is already stopping. A missing
// endpoint or a hung supervisor leaves the scheduler as the final fallback.
// onSent lets the caller release the registration lock before the wait.
func RequestStop(name string, escalate bool, onSent func()) bool {
	s := readSnapshot(name)
	if s == nil || s.StopMethod == "" || (escalate && s.Phase != Stopping) {
		return false
	}
	delay, err := time.ParseDuration(s.StopTimeout)
	if err != nil || delay <= 0 {
		return false
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, s.SupervisorPID)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(process)
	if created(process) != s.Created {
		return false
	}
	sid, key, err := identity(name)
	if err != nil {
		return false
	}
	action := "stop"
	if escalate {
		action = "force"
	}
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE|windows.READ_CONTROL, false, signalName(key, s, action))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	if !ownedBy(h, sid) {
		return false
	}
	handles := []windows.Handle{process}
	if !escalate {
		// A second terminal can also interrupt the controller's long
		// wait if the supervisor hangs after acknowledging the stop.
		force, err := windows.OpenEvent(windows.SYNCHRONIZE|windows.READ_CONTROL, false, signalName(key, s, "force"))
		if err == nil {
			defer windows.CloseHandle(force)
			if ownedBy(force, sid) {
				handles = append(handles, force)
			}
		}
	}
	if windows.SetEvent(h) != nil {
		return false
	}
	if onSent != nil {
		onSent()
	}
	if escalate {
		return waitSignal(process, 5*time.Second)
	}
	return s.waitForExit(name, handles, delay)
}

// The first handle is the process, the optional second one requests force.
// Allow a short interval for final Job cleanup beyond the grace period.
func (s *snapshot) waitForExit(name string, handles []windows.Handle, delay time.Duration) bool {
	const cleanup = 2 * time.Second
	process := handles[0]
	if s.StopMethod == "force" {
		return waitSignal(process, cleanup)
	}
	deadline := time.Now().Add(delay)
	result := waitAny(handles, min(delay, cleanup))
	if result == uint32(windows.WAIT_TIMEOUT) && time.Until(deadline) > 0 {
		// Only an acknowledged request gets the full configured timeout.
		ack := readSnapshot(name)
		if ack != nil && ack.Phase == Stopping && ack.SupervisorPID == s.SupervisorPID && ack.Created == s.Created {
			result = waitAny(handles, time.Until(deadline))
		}
	}
	return result == windows.WAIT_OBJECT_0 || waitSignal(process, cleanup)
}
