package logfile

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/eventlog"
	"golang.org/x/sys/windows"
)

func testFile(t *testing.T, path string, c config.Config, stamp bool) *File {
	t.Helper()
	f, err := Open(path, c, stamp, func(id uint32, err error) {
		t.Errorf("unexpected event %d: %v", id, err)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}

func checkData(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Errorf("%s: got %q, want %q, error %v", path, data, want, err)
	}
}

func TestLogRetention(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "worker.log")
	c := config.Config{LogRotate: "online", LogRotateSize: "2", LogRotateKeep: "1"}
	f := testFile(t, path, c, false)
	now := time.Date(2026, 12, 31, 23, 59, 59, 0, time.Local)
	archive := func(i int) string {
		return filepath.Join(dir, "worker."+now.Add(time.Duration(i)*time.Millisecond).Format(archiveFormat)+".log")
	}
	if err := os.WriteFile(archive(0), []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	f.write([]byte("a\nb\n"), now)
	checkData(t, archive(1), "a\n")
	if order, err := inspect(archive(1), ""); err != nil || order == "" {
		t.Fatalf("marker: %s, %v", order, err)
	}
	f.write([]byte("c\n"), now)
	checkData(t, archive(0), "unrelated")
	checkData(t, archive(2), "b\n")
	checkData(t, path, "c\n")
	if _, err := os.Stat(archive(1)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old archive: %v", err)
	}
}

func TestLogLocked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locked.log")
	c := config.Config{LogRotate: "online", LogRotateSize: "2"}
	f := testFile(t, path, c, false)
	if !errors.Is(Probe(path), windows.ERROR_SHARING_VIOLATION) {
		t.Fatal("another writer can open the same output")
	}
	viewer, err := os.Open(path) // shares read/write, not delete
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	var events []uint32
	f.report = func(id uint32, err error) { events = append(events, id) }
	now := time.Now()
	f.write([]byte("1\n2\n3\n"), now)
	checkData(t, path, "1\n2\n3\n")
	viewer.Close()
	f.write([]byte("4\n"), now.Add(retryDelay))
	checkData(t, path, "4\n")
	if len(events) != 1 || events[0] != eventlog.LogRotate {
		t.Fatalf("events: %v", events)
	}
}

func TestLogReadBoundaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output")
	f := testFile(t, path, config.Config{LogRotate: "online", LogRotateSize: "0", LogRotateInterval: "daily"}, true)
	a := time.Date(2026, 12, 31, 23, 59, 59, 123000000, time.Local)
	b := a.Add(2 * time.Second)
	f.write([]byte("one\r"), a)
	checkData(t, path, "2026-12-31 23:59:59.123 one\r")
	f.write([]byte("\n\xff\r\n\nlast"), b)
	checkData(t, path+"."+b.Format(archiveFormat), "2026-12-31 23:59:59.123 one\r\n")
	checkData(t, path, "2027-01-01 00:00:01.123 \xff\r\n2027-01-01 00:00:01.123 \n2027-01-01 00:00:01.123 last")
}

func TestLogNoNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".log")
	f := testFile(t, path, config.Config{LogRotate: "online", LogRotateSize: "32"}, false)
	b := bytes.Repeat([]byte{0xff}, maxOverrun+41)
	f.Copy(bytes.NewReader(b))
	matches, err := filepath.Glob(path + ".*")
	if err != nil || len(matches) != 1 {
		t.Fatalf("matches: %v, %v", matches, err)
	}
	info, err := os.Stat(matches[0])
	if err != nil || info.Size() != maxOverrun+32 {
		t.Fatalf("unexpected archive length: %v, %v", info, err)
	}
	checkData(t, path, string(b[len(b)-9:]))
}

func TestLogCalendar(t *testing.T) {
	// Sunday, January 1 crosses both a month and a year before Monday.
	local := time.FixedZone("test", 5*3600+1800)
	now := time.Date(2023, 1, 1, 15, 23, 45, 567000000, local)
	for interval, want := range map[string]string{
		"hourly": "2023-01-01 15:00", "daily": "2023-01-01 00:00",
		"weekly": "2022-12-26 00:00", "monthly": "2023-01-01 00:00",
	} {
		got := periodStart(now, interval)
		if got.Format("2006-01-02 15:04") != want || got.Second() != 0 || got.Nanosecond() != 0 || got.Location() != local {
			t.Errorf("%s: got %s, want %s", interval, got, want)
		}
		if periodStart(got.Add(-time.Nanosecond), interval).Equal(got) || !periodStart(got, interval).Equal(got) {
			t.Errorf("wrong boundary for %s", interval)
		}
	}
	if !periodStart(now, "off").IsZero() {
		t.Error("off enabled rotation")
	}
	for _, tc := range []struct {
		bytes int64
		hours int
		want  bool
	}{
		{0, 24, false}, {9, 1, false}, {10, 1, true}, {1, 9, true}, {10, 9, true}, {1, -24, false},
	} {
		f := File{period: periodStart(now, "daily"), size: tc.bytes, limit: 10}
		if got := f.due(periodStart(now.Add(time.Duration(tc.hours)*time.Hour), "daily")); got != tc.want {
			t.Errorf("size or time %+v: got %t", tc, got)
		}
	}
}

func TestLogBatchAndRepeatedHour(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "many.log")
	c := config.Config{LogRotate: "online", LogRotateSize: "2", LogRotateKeep: "2"}
	f := testFile(t, path, c, false)
	first := time.Date(2026, 11, 1, 1, 59, 59, 0, time.FixedZone("EDT", -4*3600))
	second := time.Date(2026, 11, 1, 1, 0, 0, 0, time.FixedZone("EST", -5*3600))
	if !periodStart(second, "hourly").After(periodStart(first, "hourly")) {
		t.Fatal("repeated local hour did not start a new period")
	}
	f.write([]byte("1\n2\n3\n4\n5\n6\n"), first)
	checkData(t, filepath.Join(dir, "many.20261101-015959.003.log"), "4\n")
	checkData(t, filepath.Join(dir, "many.20261101-015959.004.log"), "5\n")
	f.write([]byte("7\n8\n"), second)
	checkData(t, filepath.Join(dir, "many.20261101-010000.000.log"), "6\n")
	checkData(t, filepath.Join(dir, "many.20261101-010000.001.log"), "7\n")
	checkData(t, path, "8\n")
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 3 {
		t.Fatalf("unexpected files: %v %v", entries, err)
	}
}

func TestLogPreserveChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.txt")
	c := config.Config{LogRotate: "online", LogRotateSize: "2", LogRotateKeep: "1"}
	f := testFile(t, path, c, false)
	now := time.Now()
	f.write([]byte("1\n2\n"), now)
	old := filepath.Join(dir, "app."+now.Format(archiveFormat)+".txt")
	if err := os.WriteFile(old, []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	f.write([]byte("3\n"), now)
	checkData(t, old, "modified")
	replaced := filepath.Join(dir, "external")
	if err := os.Rename(path, replaced); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	var id uint32
	f.report = func(i uint32, err error) { id = i }
	f.write([]byte("4\n"), now)
	if id != eventlog.LogRotate {
		t.Fatalf("missing rotation failure: %d", id)
	}
	checkData(t, path, "replacement")
	checkData(t, replaced, "3\n4\n")
}

func TestLogDrainAfterWriteFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "err.log")
	f := testFile(t, path, config.Config{}, true)
	handle := f.TakeHandle()
	defer func() { f.handle = handle }()
	var events []uint32
	f.report = func(id uint32, err error) { events = append(events, id) }
	src := bytes.NewReader(bytes.Repeat([]byte("x\n"), 100000))
	f.Copy(src)
	if src.Len() != 0 || len(events) != 1 || events[0] != eventlog.LogWrite {
		t.Fatalf("unread bytes: %d, events: %v", src.Len(), events)
	}
	f.handle = handle
	f.write([]byte("dropped\n"), f.retryWrite.Add(-time.Nanosecond))
	checkData(t, path, "")
	f.write([]byte("ok\n"), f.retryWrite)
	checkData(t, path, f.retryWrite.Format(stampFormat)+"ok\n")
}

func TestLogOverrunAfterMidnight(t *testing.T) {
	path := filepath.Join(t.TempDir(), "midnight.log")
	// The default size limit is still enabled but nowhere near full.
	f := testFile(t, path, config.Config{LogRotate: "online", LogRotateInterval: "daily"}, false)
	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local)
	f.write([]byte("old"), now.Add(-time.Second))
	var buf [32 << 10]byte
	for i := 0; i < maxOverrun/len(buf); i++ {
		f.write(buf[:], now)
	}
	f.write([]byte("new"), now)
	if info, err := os.Stat(path); err != nil || info.Size() != 3 {
		t.Fatalf("overrun not bounded on time: %v %v", info, err)
	}
	checkData(t, path, "new")
}
