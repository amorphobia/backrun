//go:build ignore

// Generate the Windows resources using the same version as the command line.
package main

import (
	"log"
	"os"
	"os/exec"
	"strings"

	"github.com/amorphobia/backrun/internal/version"
)

func main() {
	numeric := strings.ReplaceAll(version.Number, ".", ",") + ",0"
	cmd := exec.Command("windres", "-F", "pe-x86-64", "-O", "coff",
		"-DBACKRUN_VERSION="+version.Number, "-DBACKRUN_NUMERIC_VERSION="+numeric,
		"-i", "assets/backrun.rc", "-o", "backrun_windows_amd64.syso")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		log.Fatal(err)
	}
}
