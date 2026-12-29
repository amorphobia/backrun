package instance

import (
	"bytes"
	"crypto/sha256"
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
	if d == nil || d.VersionState != VersionSame || d.Phase != Running || d.SupervisorPID != uint32(os.Getpid()) || d.ProcessPID == nil || *d.ProcessPID != 12 ||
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

	// A snapshot may include configV1 without retry counters or limits.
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

func TestExecutableFingerprint(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(data)
	name := fmt.Sprintf("%d-%s", os.Getpid(), t.Name())
	cfg := config.Config{Executable: `C:\test.exe`}
	p := Publish(name, cfg)
	if p == nil {
		t.Fatal("could not create mapping")
	}
	defer p.Close()
	p.Started(12, time.Now(), 0)
	if !bytes.Equal(p.data.ExeSHA256, want[:]) {
		t.Fatal("supervisor did not publish the complete EXE digest")
	}
	check := func(state string) {
		t.Helper()
		p.send()
		d := Read(name, cfg)
		if d == nil || d.VersionState != state || d.ConfigState != ConfigApplied {
			t.Fatalf("expected %s with applied configuration, got %+v", state, d)
		}
	}
	// A missing revision would be inconclusive without the digest.
	p.data.Revision = ""
	check(VersionSame)
	if p.data.versionState(nil) != VersionUnknown {
		t.Fatal("missing local digest did not fall back to metadata")
	}
	want[0] ^= 1
	p.data.ExeSHA256 = want[:]
	check(VersionDifferent)
	p.data.ExeSHA256 = nil
	check(VersionUnknown)
	p.data.ExeSHA256 = []byte{1, 2, 3}
	check(VersionUnknown)
	p.data.ExeSHA256 = nil
	p.data.Version += "-older"
	check(VersionDifferent)
}

func TestSnapshotPageCapacity(t *testing.T) {
	name := fmt.Sprintf("%d-%s", os.Getpid(), t.Name())
	cfg := config.Config{Executable: `C:\test.exe`}
	p := Publish(name, cfg)
	if p == nil {
		t.Fatal("could not create mapping")
	}
	defer p.Close()
	p.Started(12, time.Now(), 0)
	// Fill the entire 4 KiB page except for the CRC32 header.
	const capacity = 4096 - 4
	payload, err := json.Marshal(p.data)
	if err != nil || len(payload) > capacity {
		t.Fatalf("initial payload uses %d bytes: %v", len(payload), err)
	}
	p.data.Revision += strings.Repeat("a", capacity-len(payload))
	p.send()
	if d := Read(name, cfg); d == nil || d.Revision != p.data.Revision {
		t.Fatal("full 4 KiB snapshot did not round-trip")
	}
	p.data.Revision += "a"
	p.send()
	if Read(name, cfg) != nil {
		t.Fatal("oversized snapshot left stale data available")
	}
}

func TestRetrySnapshotFits(t *testing.T) {
	// Include large counters, long delays and the full executable digest.
	now := time.Date(2026, 12, 29, 10, 0, 0, 123456789, time.FixedZone("UTC+8", 8*3600))
	delay := time.Duration(math.MaxInt64)
	s := snapshot{Created: now.UnixNano(), Fingerprints: fingerprints(config.Config{}), MaxDelay: delay, ResetAfter: delay}
	s.ExeSHA256 = make([]byte, sha256.Size)
	s.Runtime = Runtime{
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
	// Basic instance fields remain at the top level of the JSON payload.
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
		if err != nil || bytes.Contains(data, []byte("configV1")) || bytes.Contains(data, []byte("sha256")) || bytes.Contains(data, []byte("private")) {
			t.Fatal("digests or private values appeared in public details", err)
		}
		d = Read(name, cfg)
		if d == nil || d.ConfigState != ConfigApplied || d.ChangedKeys == nil || len(d.ChangedKeys) != 0 {
			t.Fatalf("reverting the edit did not clear pending changes: %+v", d)
		}
	}
	// No configV1, or an unrecognized layout. Neither is evidence
	// that the running instance matches the saved definition.
	p.data.Version = version.Number + "-other"
	p.data.ExeSHA256 = nil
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
	d := Details{Runtime: Runtime{Version: "1.0", UptimeSeconds: 90061}}
	if d.UptimeText() != "25:01:01" {
		t.Fatal(d.UptimeText())
	}
	for _, tc := range []struct {
		revision string
		modified bool
		want     string
	}{
		{"0e4bcc601212", true, "1.0 (0e4bcc6-dirty)"},
		{"0e4bcc601212", false, "1.0 (0e4bcc6)"},
		{"", false, "1.0 (提交未知)"},
		{"", true, "1.0 (提交未知)"},
	} {
		d.Revision, d.Modified = tc.revision, tc.modified
		if got := d.BuildText(); got != tc.want {
			t.Errorf("BuildText() = %q, want %q", got, tc.want)
		}
	}
}
