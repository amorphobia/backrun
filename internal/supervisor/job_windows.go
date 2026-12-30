package supervisor

import (
	"runtime"
	"time"
	"unsafe"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"golang.org/x/sys/windows"
)

// WinBase.h: ProcThreadAttributeValue(ProcThreadAttributeJobList, FALSE, TRUE, FALSE).
const procThreadAttributeJobList = 0x0002000D

func runOnce(c config.Config, env []uint16, log *events, round *attempt) (uint32, *failure) {
	std := streams{log: log}
	defer std.close()
	if f := std.prepare(c); f != nil {
		return 0, f
	}

	// No security attributes and no name: only this supervisor holds the
	// Job handle. Task Scheduler terminating us also closes the last handle.
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, &failure{eventlog.Job, "CreateJobObjectW", err}
	}
	defer windows.CloseHandle(job)
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	// These x/sys wrappers accept a uintptr, so stack relocation while
	// resolving the Windows procedure cannot update the buffer address.
	var pin runtime.Pinner
	pin.Pin(&limits)
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	pin.Unpin()
	if err != nil {
		return 0, &failure{eventlog.Job, "SetInformationJobObject", err}
	}

	var release func()
	if round.consecutive > 0 {
		release, err = round.guard(round.live.StopHandle())
		if err != nil {
			if round.live.WaitStop(0) {
				return 0, nil
			}
			return 0, &failure{eventlog.Config, "retry-permit", err}
		}
	}
	process, f := launch(c, std, job, env, round)
	if release != nil {
		release()
	}
	if f != nil {
		return 0, f
	}
	defer windows.CloseHandle(process)
	log.emit(eventlog.Started, eventlog.Message{})
	if stop := round.live.StopHandle(); stop != 0 {
		state, err := windows.WaitForMultipleObjects([]windows.Handle{stop, process}, false, windows.INFINITE)
		if err != nil {
			return 0, &failure{eventlog.Process, "wait", err}
		}
		if state == windows.WAIT_OBJECT_0 {
			return 0, round.stopJob(job, c, log)
		}
	} else if _, err := windows.WaitForSingleObject(process, windows.INFINITE); err != nil {
		return 0, &failure{eventlog.Process, "WaitForSingleObject", err}
	}
	var code uint32
	if err := windows.GetExitCodeProcess(process, &code); err != nil {
		return 0, &failure{eventlog.Process, "GetExitCodeProcess", err}
	}
	// A launcher may exit after handing off to a successor. A Job handle
	// need not be signaled on natural completion, so query the live count.
	for {
		n, err := activeProcesses(job)
		if err != nil {
			return 0, &failure{eventlog.Job, "QueryInformationJobObject", err}
		}
		if n == 0 {
			return code, nil
		}
		round.live.HandedOff()
		if round.live.WaitStop(100 * time.Millisecond) {
			return 0, round.stopJob(job, c, log)
		}
	}
}

func launch(c config.Config, std streams, job windows.Handle, env []uint16, round *attempt) (windows.Handle, *failure) {
	exe, err := windows.UTF16PtrFromString(c.Executable)
	if err != nil {
		return 0, &failure{eventlog.Config, "executable", err}
	}
	cmd := windows.ComposeCommandLine(append([]string{c.Executable}, c.Arguments...))
	args, err := windows.UTF16PtrFromString(cmd)
	if err != nil {
		return 0, &failure{eventlog.Config, "arguments", err}
	}
	dir, err := windows.UTF16PtrFromString(c.Directory())
	if err != nil {
		return 0, &failure{eventlog.Config, "directory", err}
	}

	attrs, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return 0, &failure{eventlog.Process, "InitializeProcThreadAttributeList", err}
	}
	defer attrs.Delete()
	if err := attrs.Update(procThreadAttributeJobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return 0, &failure{eventlog.Job, "UpdateProcThreadAttribute(JOB_LIST)", err}
	}
	size := uintptr(len(std.handles)) * unsafe.Sizeof(std.in)
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&std.handles[0]), size); err != nil {
		return 0, &failure{eventlog.Stream, "UpdateProcThreadAttribute(HANDLE_LIST)", err}
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = std.in, std.out, std.stderr
	si.ProcThreadAttributeList = attrs.List()
	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_NO_WINDOW | windows.CREATE_SUSPENDED)
	var block *uint16
	if len(env) != 0 {
		flags |= windows.CREATE_UNICODE_ENVIRONMENT
		block = &env[0]
	}
	if err := windows.CreateProcess(exe, args, nil, nil, true, flags, block, dir, &si.StartupInfo, &pi); err != nil {
		return 0, &failure{eventlog.Process, "CreateProcessW", err}
	}
	defer windows.CloseHandle(pi.Thread)

	// Job assignment is part of CreateProcessW. Verify it before letting
	// the only possible member of this new Job execute any user code.
	n, err := activeProcesses(job)
	if err == nil && n != 1 {
		err = windows.ERROR_INVALID_STATE
	}
	if err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Process)
		return 0, &failure{eventlog.Job, "verify-job", err}
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Process)
		return 0, &failure{eventlog.Process, "ResumeThread", err}
	}
	round.started = time.Now()
	round.live.Started(pi.ProcessId, round.started, round.consecutive)
	return pi.Process, nil
}

func activeProcesses(job windows.Handle) (uint32, error) {
	// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION from winnt.h.
	var info struct {
		times                                 [4]int64
		pageFaults, total, active, terminated uint32
	}
	var pin runtime.Pinner
	pin.Pin(&info)
	err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	pin.Unpin()
	return info.active, err
}
