package eventlog

import (
	"encoding/xml"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"github.com/amorphobia/backrun/internal/i18n"
	"golang.org/x/sys/windows"
)

var (
	wevtapi   = windows.NewLazySystemDLL("wevtapi.dll")
	evtQuery  = wevtapi.NewProc("EvtQuery")
	evtNext   = wevtapi.NewProc("EvtNext")
	evtRender = wevtapi.NewProc("EvtRender")
	evtClose  = wevtapi.NewProc("EvtClose")
)

const (
	evtQueryChannelPath      = 0x001
	evtQueryReverseDirection = 0x200
	evtRenderEventXML        = 1
)

type Query struct {
	Name   string
	System bool
	Limit  int
}

func (q Query) matches(e Entry) bool {
	if q.System {
		return e.Scope == "system"
	}
	return q.Name == "" || (e.Scope == "task" && strings.EqualFold(q.Name, e.Name))
}

// Read returns the newest matching records first. A zero Query selects all
// retained events. Never interpolate task names into XPath.
func Read(q Query) ([]Entry, error) {
	if q.System && q.Name != "" {
		return nil, errors.New(i18n.Text().EventQuerySystemName)
	}
	if q.Limit < 0 {
		return nil, errors.New(i18n.Text().EventLimitNegative)
	}
	// EvtQuery's result set must stay on its creating OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	channel := windows.StringToUTF16Ptr("Application")
	filter := windows.StringToUTF16Ptr("*[System[Provider[@Name='" + source + "']]]")
	query, _, err := evtQuery.Call(0, uintptr(unsafe.Pointer(channel)), uintptr(unsafe.Pointer(filter)),
		evtQueryChannelPath|evtQueryReverseDirection)
	if query == 0 {
		return nil, fmt.Errorf(i18n.Text().EventQueryApplication, err)
	}
	defer evtClose.Call(query)

	entries := make([]Entry, 0)
	var batch [32]uintptr
	buf := make([]uint16, 2048)
	for {
		var count uint32
		ok, _, err := evtNext.Call(query, uintptr(len(batch)), uintptr(unsafe.Pointer(&batch[0])),
			windows.INFINITE, 0, uintptr(unsafe.Pointer(&count)))
		if ok == 0 {
			if err == windows.ERROR_NO_MORE_ITEMS {
				return entries, nil
			}
			return nil, fmt.Errorf(i18n.Text().EventReadApplication, err)
		}
		for _, handle := range batch[:count] {
			entry, err := render(handle, buf)
			evtClose.Call(handle)
			// Closing the query also closes any unconsumed batch handles.
			if err != nil {
				return nil, fmt.Errorf(i18n.Text().EventReadRecord, err)
			}
			if !q.matches(entry) {
				continue
			}
			entries = append(entries, entry)
			if len(entries) == q.Limit {
				return entries, nil
			}
		}
	}
}

func render(handle uintptr, buf []uint16) (Entry, error) {
	// EvtRender sizes are in bytes, including the terminating UTF-16 NUL.
	for {
		var used, properties uint32
		ok, _, err := evtRender.Call(0, handle, evtRenderEventXML, uintptr(len(buf)*2),
			uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&used)), uintptr(unsafe.Pointer(&properties)))
		if ok != 0 {
			return decode([]byte(windows.UTF16ToString(buf[:used/2])))
		}
		if err != windows.ERROR_INSUFFICIENT_BUFFER || int(used) <= len(buf)*2 {
			return Entry{}, err
		}
		buf = make([]uint16, (used+1)/2)
	}
}

// Decode the raw insertion string, which also works for events written by
// older Backrun releases without a registered event message resource.
func decode(data []byte) (Entry, error) {
	var record struct {
		ID      uint32 `xml:"System>EventID"`
		Level   int    `xml:"System>Level"`
		Created struct {
			Time time.Time `xml:"SystemTime,attr"`
		} `xml:"System>TimeCreated"`
		Data []string `xml:"EventData>Data"`
	}
	if err := xml.Unmarshal(data, &record); err != nil {
		return Entry{}, err
	}
	e := Entry{Time: record.Created.Time.Local(), ID: record.ID, Scope: "task"}
	if e.ID >= 400 && e.ID < 600 {
		e.Scope = "system"
	}
	switch record.Level {
	case 1, 2:
		e.Level = "error"
	case 3:
		e.Level = "warning"
	case 4:
		e.Level = "info"
	default:
		e.Level = "unknown"
	}
	if len(record.Data) != 0 {
		e.Message = record.Data[0]
		if len(record.Data) == 2 && e.localize(record.Data[1]) {
			return e, nil
		}
		// A task name can itself contain a closing bracket and space.
		if i := strings.LastIndex(e.Message, "] "); e.Scope == "task" && i > 1 && e.Message[0] == '[' {
			e.Name, e.Message = e.Message[1:i], e.Message[i+2:]
		}
	}
	return e, nil
}
