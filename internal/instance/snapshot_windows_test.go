package instance

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/version"
	"golang.org/x/sys/windows"
)

func TestLiveDetails(t *testing.T) {
	name := fmt.Sprintf("测试-%d-%s", os.Getpid(), t.Name())
	if Read(name) != nil {
		t.Fatal("missing supervisor returned a snapshot")
	}
	p := Publish(name)
	if p == nil {
		t.Fatal("could not create mapping")
	}
	defer p.Close()
	if Read(name) != nil {
		t.Fatal("empty mapping interpreted as a running process")
	}
	p.Started(12)
	d := Read(name)
	if d == nil || d.Phase != Running || d.SupervisorPID != uint32(os.Getpid()) || d.ProcessPID == nil || *d.ProcessPID != 12 ||
		d.RestartCount != 0 || d.Version != version.Number || d.NextRestartAt != nil || d.StartedAt.IsZero() || d.UptimeSeconds < 0 {
		t.Fatalf("running: %+v", d)
	}
	if Read(name+"-other") != nil {
		t.Fatal("snapshot crossed task names")
	}
	var page [pageSize]byte
	if !readPage(name, &page) || decode(page[:]) == nil {
		t.Fatal("could not copy published snapshot")
	}
	page[0] ^= 1
	if decode(page[:]) != nil {
		t.Fatal("accepted a torn snapshot")
	}
	p.HandedOff()
	d = Read(name)
	if d == nil || d.Phase != Handoff || d.ProcessPID != nil || d.RestartCount != 0 {
		t.Fatalf("handoff: %+v", d)
	}
	ended := p.data.StartedAt.Add(12*time.Second + 500*time.Millisecond)
	next := ended.Add(time.Minute)
	p.WaitingUntil(ended, next)
	d = Read(name)
	if d == nil || d.Phase != Waiting || d.UptimeSeconds != 12 || d.ProcessPID != nil ||
		d.NextRestartAt == nil || !d.NextRestartAt.Equal(next) || d.RestartCount != 0 {
		t.Fatalf("waiting: %+v", d)
	}
	p.Started(34)
	d = Read(name)
	if d == nil || d.Phase != Running || d.ProcessPID == nil || *d.ProcessPID != 34 || d.RestartCount != 1 || d.NextRestartAt != nil {
		t.Fatalf("restarted: %+v", d)
	}
	p.data.Created++
	p.send()
	if Read(name) != nil {
		t.Fatal("accepted a reused supervisor PID")
	}
	p.Close()
	if Read(name) != nil {
		t.Fatal("snapshot survived publisher exit")
	}
	again := Publish(name)
	defer again.Close()
	if again == nil {
		t.Fatal("could not reuse publisher name")
	}
}

func TestReaderOverlapsRestart(t *testing.T) {
	name := fmt.Sprintf("%d-%s", os.Getpid(), t.Name())
	old := Publish(name)
	if old == nil {
		t.Fatal("could not create mapping")
	}
	defer old.Close()
	old.Started(12)
	// Keep the object alive briefly, as a concurrent reader would.
	self := windows.CurrentProcess()
	var reader windows.Handle
	if err := windows.DuplicateHandle(self, old.handle, self, &reader, windows.FILE_MAP_READ, false, 0); err != nil {
		t.Fatal(err)
	}
	old.Close()
	done := make(chan struct{})
	time.AfterFunc(time.Millisecond, func() {
		windows.CloseHandle(reader)
		close(done)
	})
	next := Publish(name)
	defer next.Close()
	<-done
	next.Started(34)
	if d := Read(name); d == nil || d.ProcessPID == nil || *d.ProcessPID != 34 || d.RestartCount != 0 {
		t.Fatalf("new supervisor failed to publish: %+v", d)
	}
}

func TestInvalidSnapshot(t *testing.T) {
	page := make([]byte, pageSize)
	copy(page[4:], "{invalid")
	binary.LittleEndian.PutUint32(page, crc32.ChecksumIEEE(page[4:]))
	for _, b := range [][]byte{nil, page[:5], page} {
		if decode(b) != nil {
			t.Fatal("accepted invalid data")
		}
	}
	var disabled *Publisher
	disabled.Started(1)
	disabled.HandedOff()
	disabled.WaitingUntil(time.Now(), time.Now())
	disabled.Close()
}

func TestDisplay(t *testing.T) {
	d := Details{Version: "1.0", Revision: "0123456789", Modified: true, UptimeSeconds: 90061}
	if d.UptimeText() != "25:01:01" || !strings.Contains(d.BuildText(), "0123456，") || !strings.Contains(d.BuildText(), "未提交") {
		t.Fatal(d.UptimeText(), d.BuildText())
	}
}
