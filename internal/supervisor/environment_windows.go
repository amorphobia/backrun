package supervisor

import (
	"errors"
	"os"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/amorphobia/backrun/internal/config"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Capture the supervisor environment once for all attempts. A nil block
// preserves CreateProcess's normal inheritance for unconfigured tasks.
func taskEnvironment(rules []config.EnvVar) ([]uint16, error) {
	if len(rules) == 0 {
		return nil, nil
	}
	inherited := os.Environ()
	if inherited == nil {
		return nil, errors.New("cannot read supervisor environment")
	}
	return environmentBlock(inherited, rules)
}

func environmentBlock(inherited []string, rules []config.EnvVar) ([]uint16, error) {
	// Sort by case-insensitive UTF-16 names, not the entire NAME=value
	// strings. Keep a rule after the inherited entry for the same name.
	type entry struct {
		key  []uint16
		line string // empty for a removal, distinct from NAME=
	}
	entries := make([]entry, 0, len(inherited)+len(rules))
	add := func(name, line string) {
		key := utf16.Encode([]rune(config.EnvNameKey(name)))
		entries = append(entries, entry{key, line})
	}
	for _, line := range inherited {
		// Windows per-drive working directories have names like "=C:".
		if len(line) > 1 {
			if i := strings.IndexByte(line[1:], '='); i >= 0 {
				add(line[:i+1], line)
			}
		}
	}
	for _, rule := range rules {
		if rule.Unset {
			add(rule.Name, "")
			continue
		}
		value := rule.Value
		if rule.Expand {
			// This wrapper only calls ExpandEnvironmentStringsW. No task
			// rule ever changes the supervisor's own environment.
			var err error
			value, err = registry.ExpandString(value)
			if err != nil {
				return nil, err
			}
		}
		add(rule.Name, rule.Name+"="+value)
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return slices.Compare(a.key, b.key) })
	var block []uint16
	for i, e := range entries {
		if e.line == "" || (i+1 < len(entries) && slices.Equal(e.key, entries[i+1].key)) {
			continue
		}
		line, err := windows.UTF16FromString(e.line)
		if err != nil {
			return nil, err
		}
		block = append(block, line...)
	}
	if len(block) == 0 {
		return []uint16{0, 0}, nil
	}
	return append(block, 0), nil
}
