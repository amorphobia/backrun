package instance

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"time"
	"unsafe"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/version"
	"golang.org/x/sys/windows"
)

// A pagefile-backed mapping lives only while there are handles or views.
// Local works without SeCreateGlobalPrivilege. The scheduler's lifetime lock
// ensures one writer. Readers never hold a lock that could stall supervision.
// All v1 readers and writers must agree on the size, including CRC padding.
const pageSize = 4 * 1024

var openMapping = windows.NewLazySystemDLL("kernel32.dll").NewProc("OpenFileMappingW")

func identity(name string) (*windows.SID, *uint16, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, nil, err
	}
	sid := user.User.Sid
	key := fmt.Sprintf(`Local\Backrun-Instance-v1-%s-%x`, sid, sha256.Sum256([]byte(name)))
	return sid, windows.StringToUTF16Ptr(key), nil
}

type snapshot struct {
	Runtime
	Created      int64         // Supervisor creation time distinguishes reused PIDs.
	ExeSHA256    []byte        `json:"sha256,omitempty"`
	Fingerprints []byte        `json:"configV1,omitempty"`
	Log          *logSettings  `json:"log,omitempty"`
	MaxDelay     time.Duration `json:"cap,omitempty"`
	ResetAfter   time.Duration `json:"stable,omitempty"`
}

type Publisher struct {
	handle      windows.Handle
	view        uintptr
	data        snapshot
	stop, force windows.Handle
}

func created(process windows.Handle) int64 {
	var start, exit, kernel, user windows.Filetime
	if windows.GetProcessTimes(process, &start, &exit, &kernel, &user) != nil {
		return 0
	}
	return start.Nanoseconds()
}

// Publish is best effort. A nil publisher is safe to use on every path.
func Publish(name string, cfg config.Config) *Publisher {
	sid, key, err := identity(name)
	if err != nil {
		return nil
	}
	sd, err := windows.SecurityDescriptorFromString(fmt.Sprintf("O:%sD:P(A;;GA;;;%s)", sid, sid))
	if err != nil {
		return nil
	}
	attr := windows.SecurityAttributes{SecurityDescriptor: sd}
	attr.Length = uint32(unsafe.Sizeof(attr))
	// During restart an in-flight reader can briefly keep the old name
	// alive. Never write into a pre-existing mapping or wait indefinitely.
	var h windows.Handle
	for attempt := 0; ; attempt++ {
		h, err = windows.CreateFileMapping(windows.InvalidHandle, &attr, windows.PAGE_READWRITE, 0, pageSize, key)
		if err == nil {
			break
		}
		if h != 0 {
			windows.CloseHandle(h)
		}
		if err != windows.ERROR_ALREADY_EXISTS || attempt == 5 {
			return nil
		}
		time.Sleep(5 * time.Millisecond)
	}
	view, err := windows.MapViewOfFile(h, windows.FILE_MAP_WRITE, 0, 0, pageSize)
	if err != nil {
		windows.CloseHandle(h)
		return nil
	}
	p := &Publisher{handle: h, view: view}
	p.data.Runtime = currentBuild()
	p.data.ExeSHA256 = version.ExecutableSHA256()
	p.data.Created = created(windows.CurrentProcess())
	p.data.SupervisorPID = windows.GetCurrentProcessId()
	p.data.StopMethod, p.data.StopTimeout = cfg.StopMode(), cfg.StopDelay().String()
	p.stop = newSignal(&attr, key, &p.data, "stop")
	p.force = newSignal(&attr, key, &p.data, "force")
	p.data.Fingerprints = fingerprints(cfg)
	p.data.Log = new(logging(cfg))
	p.data.MaxDelay, p.data.ResetAfter = cfg.MaxDelay(), cfg.ResetAfter()
	p.data.RestartLimit = new(cfg.Limit())
	return p
}

func (p *Publisher) Close() {
	if p != nil && p.view != 0 {
		for _, h := range []windows.Handle{p.stop, p.force} {
			if h != 0 {
				windows.CloseHandle(h)
			}
		}
		p.stop, p.force = 0, 0
		windows.UnmapViewOfFile(p.view)
		windows.CloseHandle(p.handle)
		p.view = 0
	}
}

func (p *Publisher) Started(pid uint32, started time.Time, consecutive uint64) {
	if p == nil {
		return
	}
	if !p.data.StartedAt.IsZero() {
		p.data.RestartCount++
	}
	p.data.Phase = Running
	p.data.ProcessPID = &pid
	p.data.StartedAt = started
	p.data.ConsecutiveRestarts = &consecutive
	p.data.RestartDelay = ""
	p.data.UptimeSeconds = 0
	p.data.NextRestartAt = nil
	p.send()
}

func (p *Publisher) HandedOff() {
	if p != nil && p.data.Phase == Running {
		p.data.Phase = Handoff
		p.data.ProcessPID = nil
		p.send()
	}
}

func (p *Publisher) WaitingUntil(ended time.Time, delay time.Duration, consecutive uint64) {
	if p != nil {
		p.data.Phase = Waiting
		p.data.ProcessPID = nil
		p.data.UptimeSeconds = int64(ended.Sub(p.data.StartedAt) / time.Second)
		p.data.ConsecutiveRestarts = &consecutive
		p.data.RestartDelay = delay.String()
		p.data.NextRestartAt = new(ended.Add(delay))
		p.send()
	}
}

// A checksum over the entire fixed-size payload lets a reader discard a
// torn copy during a transition. Only copy to/from our own mapped view.
func (p *Publisher) send() {
	if p.view == 0 {
		return
	}
	var page [pageSize]byte
	payload, err := json.Marshal(p.data)
	if err != nil || len(payload) > len(page)-4 {
		p.Close()
		return
	}
	copy(page[4:], payload)
	binary.LittleEndian.PutUint32(page[:], crc32.ChecksumIEEE(page[4:]))
	var n uintptr
	if windows.WriteProcessMemory(windows.CurrentProcess(), p.view, &page[0], pageSize, &n) != nil || n != pageSize {
		p.Close()
	}
}

// Read never creates an object. Only accept a snapshot owned by the current
// user and published by a still-live supervisor.
func readSnapshot(name string) *snapshot {
	var page [pageSize]byte
	if !readPage(name, &page) {
		return nil
	}
	return decode(page[:])
}

func Read(name string, saved config.Config) *Details {
	s := readSnapshot(name)
	if s == nil {
		return nil
	}
	d := &Details{Runtime: s.Runtime, VersionState: s.versionState(version.ExecutableSHA256())}
	// Missing retry counters imply fixed delay and unlimited restarts.
	live := settings(config.Config{})
	if s.RestartLimit != nil {
		live.maxDelay, live.limit, live.resetAfter = s.MaxDelay, *s.RestartLimit, s.ResetAfter
	}
	if s.StopMethod != "" {
		live.stopMethod = s.StopMethod
		live.stopTimeout, _ = time.ParseDuration(s.StopTimeout)
	}
	// Supervisors from before 0.21 always used direct redirection.
	if s.Log != nil {
		live.log = *s.Log
	}
	d.ChangedKeys = changes(s.Fingerprints, live, saved)
	switch {
	case d.ChangedKeys == nil:
		d.ConfigState = ConfigUnknown
	case len(d.ChangedKeys) == 0:
		d.ConfigState = ConfigApplied
	default:
		d.ConfigState = ConfigPending
	}
	return d
}

func (s *snapshot) versionState(local []byte) string {
	if len(s.ExeSHA256) != sha256.Size || len(local) != sha256.Size {
		// Without both fingerprints, compare the available build metadata.
		return s.compareMetadata(currentBuild())
	}
	if bytes.Equal(s.ExeSHA256, local) {
		return VersionSame
	}
	return VersionDifferent
}

// Release the mapping before parsing the data or checking process lifetime.
func readPage(name string, page *[pageSize]byte) bool {
	sid, key, err := identity(name)
	if err != nil {
		return false
	}
	raw, _, _ := openMapping.Call(windows.FILE_MAP_READ|windows.READ_CONTROL, 0, uintptr(unsafe.Pointer(key)))
	if raw == 0 {
		return false
	}
	h := windows.Handle(raw)
	defer windows.CloseHandle(h)
	if !ownedBy(h, sid) {
		return false
	}
	view, err := windows.MapViewOfFile(h, windows.FILE_MAP_READ, 0, 0, pageSize)
	if err != nil {
		return false
	}
	defer windows.UnmapViewOfFile(view)
	var n uintptr
	return windows.ReadProcessMemory(windows.CurrentProcess(), view, &page[0], pageSize, &n) == nil && n == pageSize
}

func ownedBy(h windows.Handle, sid *windows.SID) bool {
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	return err == nil && owner != nil && sid.Equals(owner)
}

func decode(page []byte) *snapshot {
	if len(page) != pageSize || binary.LittleEndian.Uint32(page) != crc32.ChecksumIEEE(page[4:]) {
		return nil
	}
	var s snapshot
	if json.Unmarshal(bytes.TrimRight(page[4:], "\x00"), &s) != nil || s.Created == 0 || s.StartedAt.IsZero() || s.Version == "" {
		return nil
	}
	switch s.Phase {
	case Running:
		if s.ProcessPID == nil || *s.ProcessPID == 0 || s.NextRestartAt != nil {
			return nil
		}
	case Handoff:
		if s.ProcessPID != nil || s.NextRestartAt != nil {
			return nil
		}
	case Waiting:
		if s.ProcessPID != nil || s.NextRestartAt == nil || s.UptimeSeconds < 0 {
			return nil
		}
	case Stopping:
		if s.NextRestartAt != nil {
			return nil
		}
	default:
		return nil
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, s.SupervisorPID)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(process)
	state, err := windows.WaitForSingleObject(process, 0)
	if err != nil || state != uint32(windows.WAIT_TIMEOUT) || created(process) != s.Created {
		return nil
	}
	if s.Phase != Waiting {
		uptime := time.Since(s.StartedAt)
		s.UptimeSeconds = max(0, int64(uptime/time.Second))
		if s.ConsecutiveRestarts != nil && s.ResetAfter > 0 && uptime >= s.ResetAfter {
			*s.ConsecutiveRestarts = 0
		}
	}
	return &s
}
