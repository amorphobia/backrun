package instance

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/version"
	"golang.org/x/sys/windows"
)

func TestLiveDetails(t *testing.T) {
	cfg := config.Config{Executable: `C:\test.exe`}
	name := fmt.Sprintf("测试-%d-%s", os.Getpid(), t.Name())
	if Read(name, cfg) != nil {
		t.Fatal("missing supervisor returned a snapshot")
	}
	p := Publish(name, cfg)
	if p == nil {
		t.Fatal("could not create mapping")
	}
	defer p.Close()
	if Read(name, cfg) != nil {
		t.Fatal("empty mapping interpreted as a running process")
	}
	p.Started(12, time.Now(), 0)
	d := Read(name, cfg)
	if d == nil || d.Phase != Running || d.SupervisorPID != uint32(os.Getpid()) || d.ProcessPID == nil || *d.ProcessPID != 12 ||
		d.RestartCount != 0 || d.Version != version.Number || d.NextRestartAt != nil || d.StartedAt.IsZero() || d.UptimeSeconds < 0 {
		t.Fatalf("running: %+v", d)
	}
	if Read(name+"-other", cfg) != nil {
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
	d = Read(name, cfg)
	if d == nil || d.Phase != Handoff || d.ProcessPID != nil || d.RestartCount != 0 {
		t.Fatalf("handoff: %+v", d)
	}
	ended := p.data.StartedAt.Add(12*time.Second + 500*time.Millisecond)
	next := ended.Add(time.Minute)
	p.WaitingUntil(ended, time.Minute, 0)
	d = Read(name, cfg)
	if d == nil || d.Phase != Waiting || d.UptimeSeconds != 12 || d.ProcessPID != nil ||
		d.NextRestartAt == nil || !d.NextRestartAt.Equal(next) || d.RestartCount != 0 {
		t.Fatalf("waiting: %+v", d)
	}
	p.Started(34, time.Now(), 1)
	d = Read(name, cfg)
	if d == nil || d.Phase != Running || d.ProcessPID == nil || *d.ProcessPID != 34 || d.RestartCount != 1 || d.NextRestartAt != nil {
		t.Fatalf("restarted: %+v", d)
	}
	p.data.Created++
	p.send()
	if Read(name, cfg) != nil {
		t.Fatal("accepted a reused supervisor PID")
	}
	p.Close()
	if Read(name, cfg) != nil {
		t.Fatal("snapshot survived publisher exit")
	}
	again := Publish(name, cfg)
	defer again.Close()
	if again == nil {
		t.Fatal("could not reuse publisher name")
	}
}

func TestReaderOverlapsRestart(t *testing.T) {
	cfg := config.Config{Executable: `C:\test.exe`}
	name := fmt.Sprintf("%d-%s", os.Getpid(), t.Name())
	old := Publish(name, cfg)
	if old == nil {
		t.Fatal("could not create mapping")
	}
	defer old.Close()
	old.Started(12, time.Now(), 0)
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
	next := Publish(name, cfg)
	defer next.Close()
	<-done
	next.Started(34, time.Now(), 0)
	if d := Read(name, cfg); d == nil || d.ProcessPID == nil || *d.ProcessPID != 34 || d.RestartCount != 0 {
		t.Fatalf("new supervisor failed to publish: %+v", d)
	}
}

func TestLiveRetryState(t *testing.T) {
	name := fmt.Sprintf("%d-%s", os.Getpid(), t.Name())
	cfg := config.Config{Executable: `D:\test.exe`, Restart: "always", RestartMaxDelay: "30s", RestartLimit: "4", RestartResetAfter: "1m"}
	p := Publish(name, cfg)
	if p == nil {
		t.Fatal("could not create mapping")
	}
	defer p.Close()
	p.Started(1, time.Now(), 0)
	p.Started(2, time.Now(), 1)
	p.WaitingUntil(time.Now(), 10*time.Second, 1)
	edit := cfg
	edit.RestartMaxDelay, edit.RestartLimit, edit.RestartResetAfter = "", "2", "1ns"
	d := Read(name, edit)
	if d == nil || d.ConsecutiveText() != "1 / 4 次" || d.RestartDelay != "10s" || d.RestartCount != 1 ||
		!slices.Equal(d.ChangedKeys, []string{"restart-max-delay", "restart-limit", "restart-reset-after"}) {
		t.Fatalf("waiting on original settings: %+v", d)
	}
	p.Started(3, time.Now(), 2)
	d = Read(name, edit)
	if d == nil || d.RestartCount != 2 || d.ConsecutiveText() != "2 / 4 次" || d.RestartDelay != "" {
		t.Fatalf("saved reset threshold changed a live attempt: %+v", d)
	}
	p.data.StartedAt = time.Now().Add(-time.Minute)
	p.HandedOff()
	d = Read(name, cfg)
	if d == nil || d.RestartCount != 2 || d.ConsecutiveText() != "0 / 4 次" || d.ConfigState != ConfigApplied {
		t.Fatalf("stable handoff: %+v", d)
	}

	// 0.12 provides configV1 without retry counters or limits.
	p.data.RestartLimit, p.data.ConsecutiveRestarts = nil, nil
	p.data.MaxDelay, p.data.ResetAfter = 0, 0
	p.send()
	cfg.RestartMaxDelay, cfg.RestartLimit, cfg.RestartResetAfter = "", "0", "60s"
	d = Read(name, cfg)
	if d == nil || d.ConfigState != ConfigApplied || d.ConsecutiveText() != "" {
		t.Fatalf("legacy defaults: %+v", d)
	}
	cfg.RestartLimit = "4"
	if d = Read(name, cfg); d == nil || d.ConfigText() != "待重启（连续重启上限）" {
		t.Fatalf("legacy diff: %+v", d)
	}
}

func TestRetrySnapshotFits(t *testing.T) {
	// Keep even large counters and long delays readable by a 0.12 reader.
	now := time.Now()
	delay := time.Duration(math.MaxInt64)
	s := snapshot{Created: now.UnixNano(), Fingerprints: fingerprints(config.Config{}), MaxDelay: delay, ResetAfter: delay}
	s.Details = Details{
		Phase: Waiting, SupervisorPID: math.MaxUint32, StartedAt: now, UptimeSeconds: math.MaxInt64 / 1_000_000_000,
		Version: "65535.65535.65535", Revision: strings.Repeat("a", 64), RestartCount: math.MaxUint64,
		NextRestartAt: new(now.Add(delay)), ConsecutiveRestarts: new(uint64(math.MaxUint64)),
		RestartLimit: new(uint64(math.MaxUint64)), RestartDelay: delay.String(),
	}
	data, err := json.Marshal(s)
	if err != nil || len(data) > pageSize-4 {
		t.Fatalf("snapshot uses %d bytes: %v", len(data), err)
	}
}

func TestConfigSnapshot(t *testing.T) {
	name := fmt.Sprintf("%d-%s", os.Getpid(), t.Name())
	cfg := config.Config{Executable: `D:\Tools\private.exe`, Arguments: []string{strings.Repeat("private-arg", 400)},
		Environment: []config.EnvVar{{Name: "PRIVATE_VAR", Value: "private-value"}}}
	p := Publish(name, cfg)
	if p == nil {
		t.Fatal("could not create mapping")
	}
	defer p.Close()
	p.Started(12, time.Now(), 0)
	var page [pageSize]byte
	if !readPage(name, &page) || bytes.Contains(page[:], []byte("private")) || bytes.Contains(page[:], []byte("PRIVATE_VAR")) {
		t.Fatal("missing snapshot or raw configuration in shared memory")
	}
	// Simulate a 0.11 reader, which ignores new fields in the original page.
	var previous struct {
		Phase   string `json:"phase"`
		Created int64
	}
	if err := json.Unmarshal(bytes.TrimRight(page[4:], "\x00"), &previous); err != nil || previous.Phase != Running || previous.Created == 0 {
		t.Fatal("incompatible snapshot", err)
	}
	edit := cfg
	edit.Arguments = nil
	edit.Environment = nil
	for _, action := range []func(){p.HandedOff, func() { p.WaitingUntil(time.Now(), time.Minute, 0) }, func() { p.Started(13, time.Now(), 1) }} {
		action()
		d := Read(name, edit)
		if d == nil || d.ConfigText() != "待重启（启动参数、环境变量）" {
			t.Fatalf("lost startup configuration: %+v", d)
		}
		data, err := json.Marshal(d)
		if err != nil || bytes.Contains(data, []byte("configV1")) || bytes.Contains(data, []byte("private")) {
			t.Fatal("configuration digests or values appeared in public details", err)
		}
		d = Read(name, cfg)
		if d == nil || d.ConfigState != ConfigApplied || d.ChangedKeys == nil || len(d.ChangedKeys) != 0 {
			t.Fatalf("reverting the edit did not clear pending changes: %+v", d)
		}
	}
	// No configV1 (0.11), or an unrecognized layout. Neither is evidence
	// that the running instance matches the saved definition.
	p.data.Version = version.Number + "-other"
	for _, bad := range [][]byte{nil, {1, 2, 3}} {
		p.data.Fingerprints = bad
		p.send()
		d := Read(name, edit)
		if d == nil || d.ConfigState != ConfigUnknown || d.ChangedKeys != nil || d.VersionState != VersionDifferent {
			t.Fatalf("unexpected legacy comparison: %+v", d)
		}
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
	disabled.Started(1, time.Now(), 0)
	disabled.HandedOff()
	disabled.WaitingUntil(time.Now(), time.Minute, 0)
	disabled.Close()
}

func TestDisplay(t *testing.T) {
	d := Details{Version: "1.0", Revision: "0123456789", Modified: true, UptimeSeconds: 90061}
	if d.UptimeText() != "25:01:01" || !strings.Contains(d.BuildText(), "0123456，") || !strings.Contains(d.BuildText(), "未提交") {
		t.Fatal(d.UptimeText(), d.BuildText())
	}
}
