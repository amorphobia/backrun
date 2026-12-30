package logfile

import (
	"bytes"
	"errors"
	"io"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"golang.org/x/sys/windows"
)

const (
	// An unterminated line must not defeat rotation indefinitely.
	maxOverrun  = 1 << 20
	retryDelay  = 5 * time.Second
	stampFormat = "2006-01-02 15:04:05.000 "
)

// File belongs to one pipe reader, or is handed directly to the child at startup.
type File struct {
	path                      string
	handle                    windows.Handle
	report                    func(uint32, error)
	stamp, online             bool
	interval                  string
	limit, size, overrun      int64
	keep                      uint64
	period, lastArchive       time.Time
	retryRotation, retryWrite time.Time
	partial                   bool
	buf                       []byte
}

// Exclude other writers only while managing rotation. Sharing delete lets
// readers that also share delete keep viewing a file across a rename.
func open(path string, mode uint32, rotate bool) (windows.Handle, windows.ByHandleFileInformation, error) {
	var info windows.ByHandleFileInformation
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, info, err
	}
	access := uint32(windows.FILE_APPEND_DATA | windows.SYNCHRONIZE)
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_DELETE)
	flags := uint32(windows.FILE_ATTRIBUTE_NORMAL)
	if rotate {
		access |= windows.FILE_READ_ATTRIBUTES
		flags |= windows.FILE_FLAG_OPEN_REPARSE_POINT
	} else {
		share |= windows.FILE_SHARE_WRITE
	}
	h, err := windows.CreateFile(p, access, share, nil, mode, flags, 0)
	if err != nil {
		return 0, info, err
	}
	if rotate {
		err = windows.GetFileInformationByHandle(h, &info)
		if err == nil && (info.NumberOfLinks != 1 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0) {
			// Renaming one of multiple names would strand the other outputs.
			err = windows.ERROR_NOT_SUPPORTED
		}
		if err != nil {
			windows.CloseHandle(h)
			return 0, info, err
		}
	}
	return h, info, nil
}

// Probe checks an existing rotation target without writing or creating it.
func Probe(path string) error {
	h, _, err := open(path, windows.OPEN_EXISTING, true)
	if err != nil {
		return err
	}
	return windows.CloseHandle(h)
}

func Open(path string, c config.Config, stamp bool, report func(uint32, error)) (*File, error) {
	rotate := c.RotationMode() != "off"
	h, info, err := open(path, windows.OPEN_ALWAYS, rotate)
	if err != nil {
		return nil, err
	}
	f := &File{path: path, handle: h, stamp: stamp, report: report, online: c.RotationMode() == "online"}
	if rotate {
		f.interval, f.limit, f.keep = c.RotationInterval(), c.RotationBytes(), c.RotationKeep()
		f.size = int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
		f.period = periodStart(time.Unix(0, info.LastWriteTime.Nanoseconds()), f.interval)
		now := time.Now()
		if f.due(periodStart(now, f.interval)) {
			f.rotate(now)
		}
	}
	return f, nil
}

func (f *File) Close() {
	if f.handle != 0 {
		windows.CloseHandle(f.handle)
		f.handle = 0
	}
}

// TakeHandle transfers ownership for startup-only rotation without a pipe.
func (f *File) TakeHandle() windows.Handle {
	h := f.handle
	f.handle = 0
	return h
}

func periodStart(now time.Time, interval string) time.Time {
	y, m, d := now.Date()
	switch interval {
	case "hourly":
		// Subtract within this hour so the repeated hour on a fall-back
		// day still has its own boundary.
		return now.Truncate(time.Second).Add(-time.Duration(now.Minute())*time.Minute - time.Duration(now.Second())*time.Second)
	case "daily":
	case "weekly":
		d -= (int(now.Weekday()) + 6) % 7
	case "monthly":
		d = 1
	default:
		return time.Time{}
	}
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
}

func (f *File) due(period time.Time) bool {
	n := f.size + int64(len(f.buf))
	return n > 0 && (f.limit > 0 && n >= f.limit || period.After(f.period))
}

// Copy drains even after an output error so a full disk does not leave the
// child blocked on a full pipe. Retry only on subsequent output.
func (f *File) Copy(src io.Reader) {
	var data [32 << 10]byte
	for {
		n, err := src.Read(data[:])
		if n > 0 {
			f.write(data[:n], time.Now())
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, windows.ERROR_BROKEN_PIPE) {
				f.report(eventlog.LogWrite, err)
			}
			return
		}
	}
}

// Batch short lines within a read, but never hold an incomplete line waiting
// for a newline. The write and rotation thresholds include timestamp bytes.
func (f *File) write(data []byte, now time.Time) {
	if now.Before(f.retryWrite) {
		return
	}
	period := periodStart(now, f.interval)
	var prefix []byte
	for len(data) > 0 {
		n := bytes.IndexByte(data, '\n') + 1
		if n == 0 {
			n = len(data)
		}
		if f.online && !now.Before(f.retryRotation) && f.due(period) {
			if !f.partial || f.overrun >= maxOverrun {
				if !f.flush(now) {
					return
				}
				f.rotate(now)
			} else {
				n = min(n, maxOverrun-int(f.overrun))
				f.overrun += int64(n)
			}
		}
		before := f.size + int64(len(f.buf))
		if before == 0 {
			f.period = period
		}
		if f.stamp && !f.partial {
			if prefix == nil {
				prefix = now.AppendFormat(nil, stampFormat)
			}
			f.buf = append(f.buf, prefix...)
		}
		// Count the part of this line beyond the size threshold, including
		// the timestamp. Don't reset a pending time-based overrun when
		// the size limit is still far away.
		if f.online && f.limit > 0 && before < f.limit && !period.After(f.period) {
			f.overrun = max(0, f.size+int64(len(f.buf))+int64(n)-f.limit)
		}
		f.buf = append(f.buf, data[:n]...)
		f.partial = data[n-1] != '\n'
		data = data[n:]
		if len(f.buf) >= 64<<10 && !f.flush(now) {
			return
		}
	}
	f.flush(now)
}

func (f *File) flush(now time.Time) bool {
	b := f.buf
	f.buf = f.buf[:0]
	for len(b) > 0 {
		var n uint32
		err := windows.WriteFile(f.handle, b, &n, nil)
		f.size += int64(n)
		if err != nil || n == 0 {
			if err == nil {
				err = io.ErrShortWrite
			}
			f.report(eventlog.LogWrite, err)
			f.retryWrite = now.Add(retryDelay)
			f.partial = false
			return false
		}
		b = b[n:]
	}
	return true
}
