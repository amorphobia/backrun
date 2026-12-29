// Package i18n provides the process-wide language selected before dispatch.
// Translations are embedded in the executable. No files are needed at runtime.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"sync"
	"sync/atomic"

	"golang.org/x/text/language"
)

//go:embed locales/*/*.json
var files embed.FS

type catalog struct {
	languageID uint32
	messages   func() *Messages
}

var (
	english = catalog{0x0409, sync.OnceValue(func() *Messages { return load("en-US") })}
	chinese = catalog{0x0804, sync.OnceValue(func() *Messages { return load("zh-CN") })}
	current atomic.Pointer[catalog]
)

func load(locale string) *Messages {
	m := new(Messages)
	paths, err := fs.Glob(files, "locales/"+locale+"/*.json")
	if err != nil || len(paths) == 0 {
		panic("missing translations for " + locale)
	}
	for _, path := range paths {
		data, err := files.ReadFile(path)
		if err != nil {
			panic(err)
		}
		if err := json.Unmarshal(data, m); err != nil {
			panic(fmt.Errorf("%s: %w", path, err))
		}
	}
	return m
}

// English is also the invariant original text of new Windows events.
func English() *Messages { return english.messages() }

// Direct package calls retain the original Chinese UI until Set is called.
func selected() *catalog {
	if m := current.Load(); m != nil {
		return m
	}
	return &chinese
}

// Text returns the selected read-only catalog.
func Text() *Messages { return selected().messages() }

// LanguageID returns the Windows LANGID for the selected catalog.
func LanguageID() uint32 { return selected().languageID }

// Set selects a resolved locale once at startup.
func Set(locale string) {
	switch locale {
	case "zh-CN":
		current.Store(&chinese)
	case "en-US":
		current.Store(&english)
	default:
		panic("unsupported locale " + locale)
	}
}

// Match in preference order. An unsupported first choice must not trigger
// the English fallback before the user's remaining choices have been tried.
func Match(preferences ...string) string {
	for _, raw := range preferences {
		tag, err := language.Parse(raw)
		if err != nil {
			continue
		}
		base, _, _ := tag.Raw()
		switch base.String() {
		case "en":
			return "en-US"
		case "zh":
			return "zh-CN"
		}
	}
	return ""
}
