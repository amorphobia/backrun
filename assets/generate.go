//go:build ignore

// Generate the Windows icon, manifest and version resources.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/png"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/amorphobia/backrun/internal/version"
	"github.com/egoist/mygo/ui"
)

func main() {
	if err := generate(); err != nil {
		log.Fatal(err)
	}
}

func generate() error {
	// Keep the ICO temporary and replace the previous resources only on success.
	dir, err := os.MkdirTemp("assets", ".resources-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := writeIcon(filepath.Join(dir, "backrun.ico")); err != nil {
		return err
	}

	numeric := strings.ReplaceAll(version.Number, ".", ",") + ",0"
	cmd := exec.Command("windres", "-F", "pe-x86-64", "-O", "coff",
		"-DBACKRUN_VERSION="+version.Number, "-DBACKRUN_NUMERIC_VERSION="+numeric,
		"-I", "..", "-i", "../backrun.rc", "-o", "backrun.syso")
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("windres: %w", err)
	}
	return os.Rename(filepath.Join(dir, "backrun.syso"), "backrun_windows_amd64.syso")
}

func writeIcon(path string) error {
	data, err := os.ReadFile("assets/backrun.svg")
	if err != nil {
		return err
	}
	icon, err := ui.ParseSVG(data)
	if err != nil {
		return fmt.Errorf("assets/backrun.svg: %w", err)
	}

	// ICONDIR followed by one 16-byte ICONDIRENTRY per PNG. Offsets are
	// relative to the beginning of the ICO, including the entire directory.
	sizes := [...]int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	dir := []byte{0, 0, 1, 0, byte(len(sizes)), 0}
	start := len(dir) + 16*len(sizes)
	var images bytes.Buffer
	for _, size := range sizes {
		src := icon
		if size < 24 {
			// The gear is 24 units tall, centered at (34, 34). Leave a
			// one-pixel margin above and below it at each small size.
			side := 24 * float64(size) / float64(size-2)
			origin := 34 - side/2
			src, err = ui.ParseSVG(fmt.Appendf(nil,
				`<svg viewBox="%g %g %g %g"><defs>%s</defs><use href="#gear"/></svg>`,
				origin, origin, side, side, data))
			if err != nil {
				return fmt.Errorf("assets/backrun.svg#gear: %w", err)
			}
		}
		offset := images.Len()
		if err := png.Encode(&images, src.Image(size, size, nil)); err != nil {
			return fmt.Errorf("encode %d px icon: %w", size, err)
		}
		// The one-byte dimension encodes 256 as zero. One plane, 32-bit RGBA.
		dir = append(dir, byte(size), byte(size), 0, 0, 1, 0, 32, 0)
		dir = binary.LittleEndian.AppendUint32(dir, uint32(images.Len()-offset))
		dir = binary.LittleEndian.AppendUint32(dir, uint32(start+offset))
	}
	return os.WriteFile(path, append(dir, images.Bytes()...), 0o644)
}
