package resultcode

import (
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/i18n"
	"golang.org/x/sys/windows"
)

func TestWindowsMessages(t *testing.T) {
	defer i18n.Set("zh-CN")
	// Compare against the installed resources rather than a particular OS
	// version's wording. Switching back also exercises the language cache.
	for _, loc := range []struct {
		name string
		lang uint32
	}{{"en-US", 0x0409}, {"zh-CN", 0x0804}, {"en-US", 0x0409}} {
		i18n.Set(loc.name)
		for _, code := range []uint32{0, 0x41301, 0x41306, 0x8004131A, 0x80070002, 0x80070005, 0x80004005} {
			var buf [2048]uint16
			const flags = windows.FORMAT_MESSAGE_FROM_SYSTEM | windows.FORMAT_MESSAGE_IGNORE_INSERTS
			n, err := windows.FormatMessage(flags, 0, code, loc.lang, buf[:], nil)
			if err != nil {
				n, err = windows.FormatMessage(flags, 0, code, 0, buf[:], nil)
			}
			if err != nil {
				t.Fatalf("missing system message for %#x: %v", code, err)
			}
			want := strings.Join(strings.Fields(windows.UTF16ToString(buf[:n])), " ")
			if got := Describe(&code); got == nil || *got != want || want == "" {
				t.Errorf("%s %#x: %q, want %q", loc.name, code, Text(&code, ""), want)
			}
		}
		for code, hex := range map[uint32]string{0: "0x0", 0x41306: "0x41306"} {
			want := Windows(code)
			if loc.name == "en-US" {
				want += " "
			}
			want += "(" + hex + ")"
			if got := Text(&code, ""); got != want {
				t.Errorf("%s: got %q, want %q", loc.name, got, want)
			}
		}
	}
	if got := format(0, 32, 0xffff); got == "" || got != format(0, 32, 0) {
		t.Errorf("unavailable language did not fall back to Windows: %q", got)
	}
}

func TestResultSource(t *testing.T) {
	if Describe(nil) != nil || Text(nil, "unknown") != "unknown" {
		t.Fatal("missing history acquired a description")
	}
	for _, code := range []uint32{1, 2, 5, 23, 32, 3010, 0x80070000, 0xE0000069, 0xFFFFFFFF} {
		if msg := Describe(&code); msg != nil {
			t.Errorf("unexpected explanation for %#x: %s", code, *msg)
		}
	}
	if Windows(2) == "" || Windows(2) != Windows(0x80070002) || Windows(5) != Windows(0x80070005) {
		t.Fatal("Win32 and equivalent HRESULT descriptions differ")
	}
	if got := Text(new(uint32(2)), ""); got != "0x2" {
		t.Fatalf("treated an application exit code as a Win32 error: %q", got)
	}
	for _, code := range []uint32{0xC0000005, 0xC000013A} {
		if got := Describe(&code); got == nil || strings.ContainsAny(*got, "%\r\n\t") {
			t.Fatalf("invalid NTSTATUS message: %q", Text(&code, ""))
		}
	}
}

func TestSupervisorResults(t *testing.T) {
	defer i18n.Set("zh-CN")
	for _, locale := range []string{"en-US", "zh-CN"} {
		i18n.Set(locale)
		m := i18n.Text()
		for code, want := range map[uint32]string{
			0xE0000065: m.AppResultConfig,
			0xE0000066: m.AppResultProcess,
			0xE0000067: m.AppResultJob,
			0xE0000068: m.AppResultStream,
		} {
			if got := Describe(&code); got == nil || *got != want {
				t.Errorf("%s %#x: %q, want %q", locale, code, Text(&code, ""), want)
			}
		}
	}
}
