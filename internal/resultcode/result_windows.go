// Package resultcode explains task results and explicitly typed Windows errors.
package resultcode

import (
	"fmt"
	"strings"
	"sync"

	"github.com/amorphobia/backrun/internal/i18n"
	"golang.org/x/sys/windows"
)

// Describe is for LastTaskResult, which can also be the target's exit code.
// In particular, 2 or 5 alone is not evidence of a Win32 error.
func Describe(code *uint32) *string {
	if code == nil {
		return nil
	}
	var message string
	switch *code {
	// Backrun reserves 0xE0000000 | event ID for supervisor failures.
	case 0xE0000065:
		message = i18n.Text().AppResultConfig
	case 0xE0000066:
		message = i18n.Text().AppResultProcess
	case 0xE0000067:
		message = i18n.Text().AppResultJob
	case 0xE0000068:
		message = i18n.Text().AppResultStream
	default:
		// Success, scheduler statuses, system failure HRESULTs and NT errors.
		if *code == 0 || *code>>8 == 0x413 || *code>>28 == 8 || *code>>16 == 0xC000 {
			message = Windows(*code)
		}
	}
	if message == "" {
		return nil
	}
	return &message
}

// Text follows Task Scheduler's compact message and hexadecimal result format.
func Text(code *uint32, unknown string) string {
	if code == nil {
		return unknown
	}
	if msg := Describe(code); msg != nil {
		return fmt.Sprintf(i18n.Text().AppResultFormat, *msg, *code)
	}
	return fmt.Sprintf("0x%X", *code)
}

type messageKey struct{ code, lang uint32 }

// The GUI renders every frame, and event histories can repeat a single error.
// Bound the cache since both codes and failed lookups can come from event data.
var (
	mu       sync.Mutex
	messages = make(map[messageKey]string)
)

// Windows looks up a known Windows code in the selected UI language. Windows
// chooses a fallback language if that resource is not installed.
func Windows(code uint32) string {
	key := messageKey{code, i18n.LanguageID()}
	mu.Lock()
	defer mu.Unlock()
	if text, ok := messages[key]; ok {
		return text
	}
	text := lookup(key.code, key.lang)
	if len(messages) >= 128 {
		clear(messages)
	}
	messages[key] = text
	return text
}

var ntdll = windows.NewLazySystemDLL("ntdll.dll")

func lookup(code, lang uint32) string {
	// HRESULT_FROM_WIN32 wraps a nonzero Win32 code in the low word.
	// Do not turn an invalid failure HRESULT into a success message.
	if code>>16 == 0x8007 {
		code &= 0xffff
		if code == 0 {
			return ""
		}
	}
	if code>>16 == 0xC000 {
		// NTSTATUS messages can require exception arguments that we do not
		// have. Try the corresponding Win32 message in that case.
		if ntdll.Load() == nil {
			if text := format(ntdll.Handle(), code, lang); text != "" {
				return text
			}
		}
		errno := windows.NTStatus(code).Errno()
		if errno == 0 || errno == windows.ERROR_MR_MID_NOT_FOUND || uint32(errno) == code {
			return ""
		}
		code = uint32(errno)
	}
	return format(0, code, lang)
}

func format(module uintptr, code, lang uint32) string {
	flags := uint32(windows.FORMAT_MESSAGE_IGNORE_INSERTS | windows.FORMAT_MESSAGE_MAX_WIDTH_MASK)
	if module == 0 {
		flags |= windows.FORMAT_MESSAGE_FROM_SYSTEM
	} else {
		flags |= windows.FORMAT_MESSAGE_FROM_HMODULE
	}
	var buf [2048]uint16
	n, err := windows.FormatMessage(flags, module, code, lang, buf[:], nil)
	if err != nil && lang != 0 {
		n, err = windows.FormatMessage(flags, module, code, 0, buf[:], nil)
	}
	if err != nil {
		return ""
	}
	text := windows.UTF16ToString(buf[:n])
	// Do not expose unresolved inserts such as %1, %hs or %p. No task
	// arguments, file names or environment values are passed to Windows.
	if strings.Contains(text, "%") {
		return ""
	}
	return strings.Join(strings.Fields(text), " ")
}
