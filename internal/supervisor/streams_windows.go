package supervisor

import (
	"os"
	"unsafe"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/logfile"
	"golang.org/x/sys/windows"
)

type streams struct {
	log             *events
	done            []chan struct{}
	in, out, stderr windows.Handle
	handles         []windows.Handle
}

func (s *streams) close() {
	for _, h := range s.handles {
		windows.CloseHandle(h)
	}
	// Close the parent's pipe writers before waiting for EOF. By now all
	// processes in the Job have exited, including any successor process.
	for _, done := range s.done {
		<-done
	}
}

func (s *streams) open(path string, input bool) (windows.Handle, error) {
	access, mode := uint32(windows.GENERIC_READ), uint32(windows.OPEN_EXISTING)
	if !input {
		// Without FILE_WRITE_DATA, every write goes to EOF, even if the
		// inherited handle's file pointer is moved by the child.
		access, mode = windows.FILE_APPEND_DATA|windows.SYNCHRONIZE, windows.OPEN_ALWAYS
	}
	if config.IsNullStream(path) {
		path, mode = "NUL", windows.OPEN_EXISTING
		if !input {
			access = windows.GENERIC_WRITE
		}
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	sa := windows.SecurityAttributes{InheritHandle: 1}
	sa.Length = uint32(unsafe.Sizeof(sa))
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	h, err := windows.CreateFile(p, access, share, &sa, mode, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err == nil {
		s.handles = append(s.handles, h)
	}
	return h, err
}

func sameOutput(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if config.IsSpecialPath(a) || config.IsSpecialPath(b) {
		return false
	}
	// Also recognize different spellings and hard links to an existing file.
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

func (s *streams) output(c config.Config, stage, path string) (windows.Handle, error) {
	stamp := c.TimestampMode() == "both" || c.TimestampMode() == stage
	if config.IsNullStream(path) || !stamp && c.RotationMode() == "off" {
		return s.open(path, false)
	}
	f, err := logfile.Open(path, c, stamp, func(id uint32, err error) {
		if s.log != nil {
			s.log.emit(id, eventlog.Failure(stage, err))
		}
	})
	if err != nil {
		return 0, err
	}
	var r, w windows.Handle
	if stamp || c.RotationMode() == "online" {
		if err := windows.CreatePipe(&r, &w, nil, 0); err != nil {
			f.Close()
			return 0, err
		}
	} else {
		w = f.TakeHandle()
	}
	if err := windows.SetHandleInformation(w, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		windows.CloseHandle(w)
		if r != 0 {
			windows.CloseHandle(r)
		}
		f.Close()
		return 0, err
	}
	s.handles = append(s.handles, w)
	if r != 0 {
		done := make(chan struct{})
		s.done = append(s.done, done)
		go func() {
			defer close(done)
			defer f.Close()
			reader := os.NewFile(uintptr(r), stage)
			defer reader.Close()
			f.Copy(reader)
		}()
	}
	return w, nil
}

func (s *streams) prepare(c config.Config) *failure {
	var err error
	if s.in, err = s.open(c.Stdin, true); err != nil {
		return &failure{eventlog.Stream, "stdin", err}
	}
	if s.out, err = s.output(c, "stdout", c.Stdout); err != nil {
		return &failure{eventlog.Stream, "stdout", err}
	}
	if sameOutput(c.Stdout, c.Stderr) {
		if !config.IsNullStream(c.Stdout) && c.TimestampMode() != "off" && c.TimestampMode() != "both" {
			return &failure{eventlog.Stream, "stderr", windows.ERROR_INVALID_PARAMETER}
		}
		s.stderr = s.out
	} else if s.stderr, err = s.output(c, "stderr", c.Stderr); err != nil {
		return &failure{eventlog.Stream, "stderr", err}
	}
	return nil
}
