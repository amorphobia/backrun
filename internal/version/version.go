// Package version supplies the release number for the CLI and Windows resources.
package version

import "runtime/debug"

// Tagged builds set Number with the same linker flag for the resource
// generator and the executable. Local and master builds use this default.
var Number = "0.15.0"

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
