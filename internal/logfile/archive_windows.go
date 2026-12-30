package logfile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/amorphobia/backrun/internal/eventlog"
	"golang.org/x/sys/windows"
)

const archiveFormat = "20060102-150405.000"

func archiveParts(path string) (dir, prefix, ext string) {
	dir, name := filepath.Split(path)
	ext = filepath.Ext(name)
	if ext == name {
		ext = ""
	}
	return dir, strings.TrimSuffix(name, ext) + ".", ext
}

// Rename the validated file by handle, without replacing the destination.
// A path-based rename could move an unrelated replacement between the
// identity check and the rename. FILE_RENAME_INFO has a variable-length name.
func rename(h windows.Handle, to string) error {
	name, err := windows.UTF16FromString(to)
	if err != nil {
		return err
	}
	type renameInfo struct {
		replace uint32
		root    windows.Handle
		length  uint32
		name    [1]uint16
	}
	n := len(name) - 1
	b := make([]byte, int(unsafe.Sizeof(renameInfo{}))+2*n)
	info := (*renameInfo)(unsafe.Pointer(&b[0]))
	info.length = uint32(2 * n)
	copy(unsafe.Slice(&info.name[0], len(name)), name)
	return windows.SetFileInformationByHandle(h, windows.FileRenameInfo, &b[0], uint32(len(b)))
}

// Obtain delete access only for the rename. A viewer denying delete must
// not prevent opening the log, starting the job or continuing to append.
func (f *File) forRename() (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(f.path)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES|windows.DELETE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, err
	}
	var held, current windows.ByHandleFileInformation
	err = windows.GetFileInformationByHandle(f.handle, &held)
	if err == nil {
		err = windows.GetFileInformationByHandle(h, &current)
	}
	if err == nil && (current.NumberOfLinks != 1 || current.VolumeSerialNumber != held.VolumeSerialNumber ||
		current.FileIndexHigh != held.FileIndexHigh || current.FileIndexLow != held.FileIndexLow) {
		err = windows.ERROR_FILE_INVALID
	}
	if err != nil {
		windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

func (f *File) archive(h windows.Handle, now time.Time) (string, error) {
	dir, prefix, ext := archiveParts(f.path)
	// Several lines from one read can trigger multiple rotations. Never
	// recycle a name just pruned in the same batch.
	when := now.Truncate(time.Millisecond)
	if !when.After(f.lastArchive) {
		when = f.lastArchive.Add(time.Millisecond)
	}
	for i := 0; i < 1000; i++ {
		name := dir + prefix + when.Format(archiveFormat) + ext
		err := rename(h, name)
		if err == nil {
			f.lastArchive = when
			return name, nil
		}
		if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) && !errors.Is(err, windows.ERROR_FILE_EXISTS) {
			return "", err
		}
		when = when.Add(time.Millisecond)
	}
	return "", windows.ERROR_ALREADY_EXISTS
}

func (f *File) rotate(now time.Time) {
	f.retryRotation = now.Add(retryDelay)
	old, err := f.forRename()
	if err != nil {
		f.report(eventlog.LogRotate, err)
		return
	}
	archive, err := f.archive(old, now)
	if err != nil {
		windows.CloseHandle(old)
		f.report(eventlog.LogRotate, err)
		return
	}
	// Retain the old append handle until a new file is ready. Rollback
	// never overwrites a file another program created in the meantime.
	h, _, err := open(f.path, windows.CREATE_NEW, true)
	if err != nil {
		_ = rename(old, f.path)
		windows.CloseHandle(old)
		f.report(eventlog.LogRotate, err)
		return
	}
	var info windows.ByHandleFileInformation
	err = windows.GetFileInformationByHandle(old, &info)
	if err == nil {
		err = mark(archive, info, f.lastArchive)
	}
	windows.CloseHandle(old)
	windows.CloseHandle(f.handle)
	f.handle = h
	f.size, f.overrun = 0, 0
	f.retryRotation = time.Time{}
	if err == nil && f.keep > 0 {
		err = f.prune(archive)
	}
	if err != nil && f.keep > 0 {
		f.report(eventlog.LogCleanup, err)
	}
}

// Bind retention to the archived file and its name, never to a wildcard
// alone. If named streams are unavailable, rotation still works but pruning
// fails closed. Create the marker even for unlimited retention so that a
// later change to the limit also applies to existing Backrun archives.
const marker = ":Backrun.Rotation"

func signature(path string, info windows.ByHandleFileInformation) string {
	return fmt.Sprintf("Backrun/1 %x %x:%x %x:%x %s", info.VolumeSerialNumber,
		info.FileIndexHigh, info.FileIndexLow, info.FileSizeHigh, info.FileSizeLow, filepath.Base(path))
}

// UTC order survives daylight-saving changes even though filenames use local time.
const orderFormat = "20060102-150405.000"

func markerFile(path string, access, mode uint32) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path + marker)
	if err != nil {
		return nil, err
	}
	// The base file is held with DELETE access. os.Open does not share
	// delete, including for the file's other streams.
	h, err := windows.CreateFile(p, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE,
		nil, mode, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path+marker), nil
}

func mark(path string, info windows.ByHandleFileInformation, when time.Time) error {
	m, err := markerFile(path, windows.GENERIC_WRITE, windows.CREATE_NEW)
	if err != nil {
		return err
	}
	_, err = io.WriteString(m, when.UTC().Format(orderFormat)+signature(path, info))
	return errors.Join(err, m.Close())
}

func owned(path string, info windows.ByHandleFileInformation) (string, error) {
	m, err := markerFile(path, windows.GENERIC_READ, windows.OPEN_EXISTING)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer m.Close()
	want := signature(path, info)
	n := len(orderFormat)
	b, err := io.ReadAll(io.LimitReader(m, int64(n+len(want)+1)))
	if err != nil || len(b) != n+len(want) || string(b[n:]) != want {
		return "", err
	}
	return string(b[:n]), nil
}

// Recheck the marker and file identity on the actual handle used for deletion.
// Opening a reparse point must never follow it to another file.
func inspect(path, removeOrder string) (string, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	access := uint32(windows.FILE_READ_ATTRIBUTES)
	if removeOrder != "" {
		access |= windows.DELETE
	}
	h, err := windows.CreateFile(p, access, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &info); err != nil || info.NumberOfLinks != 1 ||
		info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return "", err
	}
	order, err := owned(path, info)
	if err == nil && order != "" && order == removeOrder {
		disposition := [4]byte{1} // FILE_DISPOSITION_INFO.DeleteFile (BOOL)
		err = windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &disposition[0], uint32(len(disposition)))
	}
	return order, err
}

func (f *File) prune(latest string) error {
	dir, prefix, ext := archiveParts(f.path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	type archive struct{ path, order string }
	var older []archive
	var first error
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || dir+name == latest || !strings.HasPrefix(name, prefix) ||
			!strings.HasSuffix(name, ext) || len(name) != len(prefix)+len(archiveFormat)+len(ext) {
			continue
		}
		stamp := name[len(prefix) : len(name)-len(ext)]
		if _, err := time.Parse(archiveFormat, stamp); err != nil {
			continue
		}
		order, err := inspect(dir+name, "")
		if err != nil && first == nil {
			first = err
		}
		if order != "" {
			older = append(older, archive{dir + name, order})
		}
	}
	slices.SortFunc(older, func(a, b archive) int { return strings.Compare(b.order, a.order) })
	// The latest archive always takes one slot, even after a clock change.
	for i, item := range older {
		if uint64(i)+1 >= f.keep {
			if _, err := inspect(item.path, item.order); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}
