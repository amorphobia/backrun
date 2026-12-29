// Package taskfile reads and writes portable Backrun task XML.
package taskfile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"golang.org/x/sys/windows"
)

// Write publishes a complete file in one move. The default move also fails if
// another writer created the destination while we were writing.
func Write(path string, data []byte, force bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".backrun-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	from, err := windows.UTF16PtrFromString(f.Name())
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	var flags uint32
	if force {
		flags = windows.MOVEFILE_REPLACE_EXISTING
	}
	return windows.MoveFileEx(from, to, flags)
}

// Read resolves relative paths against the XML file or, for "-", the current
// directory. The input reader is only used for "-".
func Read(file string, in io.Reader) (string, config.Config, error) {
	var base string
	if file == "-" {
		if in == nil {
			return "", config.Config{}, errors.New(i18n.Text().AppXMLInput)
		}
		cwd, err := os.Getwd()
		if err != nil {
			return "", config.Config{}, err
		}
		base = cwd
	} else {
		path, err := filepath.Abs(file)
		if err != nil {
			return "", config.Config{}, err
		}
		f, err := os.Open(path)
		if err != nil {
			return "", config.Config{}, err
		}
		defer f.Close()
		base, in = filepath.Dir(path), f
	}
	// Bound memory even for a pipe with no EOF. Never decode a truncated file.
	const maxSize = 16 << 20
	data, err := io.ReadAll(io.LimitReader(in, maxSize+1))
	if err != nil {
		return "", config.Config{}, fmt.Errorf(i18n.Text().AppXMLRead, err)
	}
	if len(data) > maxSize {
		return "", config.Config{}, errors.New(i18n.Text().AppXMLSize)
	}
	return config.DecodeExport(data, base)
}
