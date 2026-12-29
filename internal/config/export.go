package config

import (
	"bytes"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/amorphobia/backrun/internal/i18n"
)

var exportRoot = xml.Name{Space: "urn:backrun:export", Local: "BackrunTask"}

// encoding/xml permits unknown declaration attributes and can miss a
// non-UTF-8 declaration with whitespace around the equals sign.
var xmlDeclaration = regexp.MustCompile(`^version\s*=\s*("1\.0"|'1\.0')` +
	`(\s+encoding\s*=\s*(?i:"UTF-8"|'UTF-8'))?` +
	`(\s+standalone\s*=\s*("(yes|no)"|'(yes|no)'))?\s*$`)

// EncodeExport serializes the saved task settings, including original
// arguments and environment values, independently of the local scheduler.
func EncodeExport(name string, c Config) ([]byte, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	doc := c.document(exportRoot)
	doc.Name, doc.Description, doc.Autostart = name, c.Description, &c.Autostart
	if c.AutostartDelay > 0 {
		doc.AutostartDelay = FormatAutostartDelay(c.AutostartDelay)
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

// DecodeExport resolves relative paths against the supplied directory.
// Neither arguments nor environment values undergo path resolution.
func DecodeExport(data []byte, baseDir string) (string, Config, error) {
	if !utf8.Valid(data) {
		return "", Config{}, errors.New(i18n.Text().AppXMLUseUTF8)
	}
	if !filepath.IsAbs(baseDir) {
		return "", Config{}, errors.New(i18n.Text().AppXMLImportBase)
	}
	var c parsedXML
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	if err := c.decode(bytes.NewReader(data), exportRoot); err != nil {
		return "", Config{}, err
	}
	if err := ValidateName(c.Name); err != nil {
		return "", Config{}, err
	}
	if err := c.resolvePaths(baseDir); err != nil {
		return "", Config{}, err
	}
	if err := c.Validate(); err != nil {
		return "", Config{}, err
	}
	return c.Name, c.Config, nil
}

func (c *Config) resolvePaths(baseDir string) error {
	for _, stream := range []*string{&c.Stdin, &c.Stdout, &c.Stderr} {
		if strings.EqualFold(*stream, "NUL") {
			*stream = ""
		}
	}
	for _, field := range []*string{&c.Executable, &c.WorkingDirectory, &c.Stdin, &c.Stdout, &c.Stderr} {
		path := *field
		if path == "" || filepath.IsAbs(path) {
			continue
		}
		if err := validatePath(path); err != nil {
			return err
		}
		// Paths such as D:worker.exe and \worker.exe depend on implicit
		// drive state and cannot be resolved portably against baseDir.
		if filepath.VolumeName(path) != "" || os.IsPathSeparator(path[0]) {
			return errors.New(i18n.Text().AppXMLPathInvalid)
		}
		*field = filepath.Join(baseDir, path)
	}
	return nil
}
