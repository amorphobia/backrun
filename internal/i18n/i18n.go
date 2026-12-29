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

var (
	english = sync.OnceValue(func() *Messages { return load("en-US") })
	chinese = sync.OnceValue(func() *Messages { return load("zh-CN") })
	current atomic.Pointer[Messages]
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
func English() *Messages { return english() }

// Text returns a read-only catalog. The entry point sets the locale before
// using any component. Direct package calls retain the original Chinese UI.
func Text() *Messages {
	if m := current.Load(); m != nil {
		return m
	}
	return chinese()
}

// Set selects a resolved locale once at startup.
func Set(locale string) {
	switch locale {
	case "zh-CN":
		current.Store(chinese())
	case "en-US":
		current.Store(english())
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
