package supervisor

import (
	"os"
	"unsafe"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"golang.org/x/sys/windows"
)

type streams struct {
	in, out, stderr windows.Handle
	handles         []windows.Handle
}

func (s *streams) close() {
	for _, h := range s.handles {
		windows.CloseHandle(h)
	}
}

func (s *streams) open(path string, input bool) (windows.Handle, error) {
	access, mode := uint32(windows.GENERIC_READ), uint32(windows.OPEN_EXISTING)
	if !input {
		// Without FILE_WRITE_DATA, every write goes to EOF, even if the
		// inherited handle's file pointer is moved by the child.
		access, mode = windows.FILE_APPEND_DATA|windows.SYNCHRONIZE, windows.OPEN_ALWAYS
	}
	if path == "" {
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
	// Also recognize different spellings and hard links to an existing file.
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

func (s *streams) prepare(c config.Config) *failure {
	var err error
	if s.in, err = s.open(c.Stdin, true); err != nil {
		return &failure{eventlog.Stream, "打开 stdin", err}
	}
	if s.out, err = s.open(c.Stdout, false); err != nil {
		return &failure{eventlog.Stream, "打开 stdout", err}
	}
	if sameOutput(c.Stdout, c.Stderr) {
		s.stderr = s.out
	} else if s.stderr, err = s.open(c.Stderr, false); err != nil {
		return &failure{eventlog.Stream, "打开 stderr", err}
	}
	return nil
}
