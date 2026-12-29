// Package version supplies the release number for the CLI and Windows resources.
package version

import (
	"crypto/sha256"
	"io"
	"os"
	"runtime/debug"
	"sync"
)

// Tagged builds set Number with the same linker flag for the resource
// generator and the executable. Local and master builds use this default.
var Number = "0.19.0"

// ExecutableSHA256 returns a read-only digest of the entire EXE, or nil if
// unavailable. A running process keeps its identity across on-disk updates.
var ExecutableSHA256 = sync.OnceValue(func() []byte {
	path, err := os.Executable()
	if err != nil {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil
	}
	return h.Sum(nil)
})

// Revision reads the Go build stamp. Source archives and builds made with
// -buildvcs=false can lack it. Never look for Git on the user's machine.
func Revision() (string, bool) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", false
	}
	var commit string
	var modified bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			commit = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	return commit, modified
}
