package config

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/amorphobia/backrun/internal/i18n"
)

var taskRoot = xml.Name{Space: "urn:backrun:task", Local: "Backrun"}

type documentXML struct {
	XMLName        xml.Name
	Version        string `xml:"version,attr"`
	Name           string `xml:",omitempty"`
	Description    string `xml:",omitempty"`
	Autostart      *bool  `xml:",omitempty"`
	AutostartDelay string `xml:",omitempty"`
	Process        processXML
	Log            *logXML         `xml:",omitempty"`
	Restart        *restartXML     `xml:",omitempty"`
	Stop           *stopXML        `xml:",omitempty"`
	Environment    *environmentXML `xml:",omitempty"`
}

type processXML struct {
	Executable       string
	Arguments        []string `xml:"Arguments>Arg"`
	WorkingDirectory string   `xml:",omitempty"`
	Stdin            string   `xml:",omitempty"`
	Stdout           string   `xml:",omitempty"`
	Stderr           string   `xml:",omitempty"`
}

type logXML struct {
	Timestamp      string `xml:",omitempty"`
	Rotate         string `xml:",omitempty"`
	RotateSize     string `xml:",omitempty"`
	RotateInterval string `xml:",omitempty"`
	RotateKeep     string `xml:",omitempty"`
}

type restartXML struct {
	Policy     string `xml:",omitempty"`
	Delay      string `xml:",omitempty"`
	MaxDelay   string `xml:",omitempty"`
	Limit      string `xml:",omitempty"`
	ResetAfter string `xml:",omitempty"`
}

type stopXML struct {
	Method  string `xml:",omitempty"`
	Timeout string `xml:",omitempty"`
}

type environmentXML struct {
	Rules []ruleXML `xml:",any"`
}

type ruleXML struct {
	XMLName xml.Name
	Name    string `xml:"name,attr"`
	Expand  bool   `xml:"expand,attr,omitempty"`
	Value   string `xml:",chardata"`
}

// Encode returns the single fragment for ITaskDefinition.Data. Description
// and logon triggers live in the task definition outside this fragment.
func Encode(c Config) (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	b, err := xml.Marshal(c.document(taskRoot))
	return string(b), err
}

func (c Config) document(root xml.Name) documentXML {
	doc := documentXML{
		XMLName: root,
		Version: "1",
		Process: processXML{
			Executable: c.Executable, Arguments: c.Arguments,
			WorkingDirectory: c.WorkingDirectory,
			Stdin:            c.Stdin, Stdout: c.Stdout, Stderr: c.Stderr,
		},
	}
	log := logXML{
		Timestamp: c.LogTimestamp, Rotate: c.LogRotate, RotateSize: c.LogRotateSize,
		RotateInterval: normalizeInterval(c.LogRotateInterval), RotateKeep: c.LogRotateKeep,
	}
	if log != (logXML{}) {
		doc.Log = &log
	}
	restart := restartXML{
		Policy: c.Restart, Delay: c.RestartDelay, MaxDelay: c.RestartMaxDelay,
		Limit: c.RestartLimit, ResetAfter: c.RestartResetAfter,
	}
	if restart != (restartXML{}) {
		doc.Restart = &restart
	}
	if c.StopMethod != "" || c.StopTimeout != "" {
		doc.Stop = &stopXML{Method: c.StopMethod, Timeout: c.StopTimeout}
	}
	if len(c.Environment) != 0 {
		doc.Environment = &environmentXML{}
		for _, v := range c.Environment {
			tag := "Variable"
			if v.Unset {
				tag = "Unset"
			}
			doc.Environment.Rules = append(doc.Environment.Rules, ruleXML{
				XMLName: xml.Name{Local: tag}, Name: v.Name, Expand: v.Expand, Value: v.Value,
			})
		}
	}
	return doc
}

// Both formats share the same process settings. Only an export can
// contain the metadata stored elsewhere in a registered task.
var children = map[string][]string{
	"Backrun":     {"Process", "Log", "Restart", "Stop", "Environment"},
	"BackrunTask": {"Name", "Description", "Autostart", "AutostartDelay", "Process", "Log", "Restart", "Stop", "Environment"},
	"Process":     {"Executable", "Arguments", "WorkingDirectory", "Stdin", "Stdout", "Stderr"},
	"Arguments":   {"Arg"},
	"Log":         {"Timestamp", "Rotate", "RotateSize", "RotateInterval", "RotateKeep"},
	"Restart":     {"Policy", "Delay", "MaxDelay", "Limit", "ResetAfter"},
	"Stop":        {"Method", "Timeout"},
	"Environment": {"Variable", "Unset"},
}

func (c *Config) readAttributes(start xml.StartElement, root xml.Name) error {
	if start.Name.Space != root.Space {
		return errors.New(i18n.Text().AppXMLNamespace)
	}
	tag := start.Name.Local
	isRule := tag == "Variable" || tag == "Unset"
	v := EnvVar{Unset: tag == "Unset"}
	seen := make(map[xml.Name]bool)
	version := xml.Name{Local: "version"}
	for _, a := range start.Attr {
		if seen[a.Name] {
			return errors.New(i18n.Text().AppXMLDuplicateAttribute)
		}
		seen[a.Name] = true
		switch {
		case a.Name.Space == "xmlns" || a.Name == (xml.Name{Local: "xmlns"}):
			// Namespace declarations have already been resolved by Decoder.
		case start.Name == root && a.Name == version:
			if a.Value != "1" {
				return errors.New(i18n.Text().AppXMLVersionUnsupported)
			}
		case isRule && a.Name == (xml.Name{Local: "name"}):
			v.Name = a.Value
		case tag == "Variable" && a.Name == (xml.Name{Local: "expand"}):
			if a.Value != "true" && a.Value != "false" {
				return errors.New(i18n.Text().AppXMLExpand)
			}
			v.Expand = a.Value == "true"
		default:
			return errors.New(i18n.Text().AppXMLUnknownAttribute)
		}
	}
	if start.Name == root && !seen[version] {
		return errors.New(i18n.Text().AppXMLVersionMissing)
	}
	if isRule {
		c.Environment = append(c.Environment, v)
	}
	return nil
}

// Decode rejects unknown or duplicate data instead of letting xml.Unmarshal
// silently ignore or overwrite it. In particular, an update must never drop
// fields belonging to a future version of Backrun.
func Decode(data string) (Config, error) {
	var c parsedXML
	if err := c.decode(strings.NewReader(data), taskRoot); err != nil {
		return Config{}, err
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c.Config, nil
}

type parsedXML struct {
	Name string
	Config
}

func (c *parsedXML) decode(r io.Reader, root xml.Name) error {
	var autostart, autostartDelay string
	values := map[string]*string{
		"Name": &c.Name, "Description": &c.Description, "Autostart": &autostart,
		"AutostartDelay": &autostartDelay,
		"Executable":     &c.Executable, "WorkingDirectory": &c.WorkingDirectory,
		"Stdin": &c.Stdin, "Stdout": &c.Stdout, "Stderr": &c.Stderr,
		"Timestamp": &c.LogTimestamp, "Rotate": &c.LogRotate, "RotateSize": &c.LogRotateSize,
		"RotateInterval": &c.LogRotateInterval, "RotateKeep": &c.LogRotateKeep,
		"Policy": &c.Restart, "Delay": &c.RestartDelay,
		"MaxDelay": &c.RestartMaxDelay, "Limit": &c.RestartLimit, "ResetAfter": &c.RestartResetAfter,
		"Method": &c.StopMethod, "Timeout": &c.StopTimeout,
	}
	d := xml.NewDecoder(r)
	stack := []string{""}
	seen := make(map[string]bool)
	var text strings.Builder
	for {
		offset := d.InputOffset()
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			// Decoder errors may contain malformed input, including secrets.
			line, column := d.InputPos()
			return fmt.Errorf(i18n.Text().AppXMLInvalid, line, column)
		}
		parent := stack[len(stack)-1]
		switch t := token.(type) {
		case xml.StartElement:
			key := t.Name.Local
			if parent == "" {
				if t.Name != root || seen[key] {
					return fmt.Errorf(i18n.Text().AppXMLRoot, root.Local, root.Space)
				}
			} else if !slices.Contains(children[parent], key) || (seen[key] && parent != "Arguments" && parent != "Environment") {
				line, column := d.InputPos()
				return fmt.Errorf(i18n.Text().AppXMLElementInvalid, line, column)
			}
			if err := c.readAttributes(t, root); err != nil {
				line, column := d.InputPos()
				return fmt.Errorf(i18n.Text().AppXMLLocation, err, line, column)
			}
			seen[key] = true
			stack = append(stack, key)
		case xml.CharData:
			if parent == "Arg" || parent == "Variable" || values[parent] != nil {
				text.Write(t)
			} else if parent == "Unset" || strings.Trim(string(t), " \t\r\n") != "" {
				return errors.New(i18n.Text().AppXMLUnexpectedText)
			}
		case xml.EndElement:
			if parent == "Arg" {
				c.Arguments = append(c.Arguments, text.String())
			} else if parent == "Variable" {
				c.Environment[len(c.Environment)-1].Value = text.String()
			} else if value := values[parent]; value != nil {
				if text.Len() == 0 && parent != "Description" {
					return fmt.Errorf(i18n.Text().AppXMLEmptyElement, parent)
				}
				*value = text.String()
			}
			text.Reset()
			stack = stack[:len(stack)-1]
		case xml.Comment:
		case xml.ProcInst:
			if root != exportRoot || offset != 0 || t.Target != "xml" || !xmlDeclaration.Match(t.Inst) {
				return errors.New(i18n.Text().AppXMLDeclaration)
			}
		default:
			return errors.New(i18n.Text().AppXMLDirective)
		}
	}
	if !seen[root.Local] {
		return errors.New(i18n.Text().AppXMLMissing)
	}
	c.LogRotateInterval = normalizeInterval(c.LogRotateInterval)
	if seen["Autostart"] {
		if autostart != "true" && autostart != "false" {
			return errors.New(i18n.Text().AppXMLAutostart)
		}
		c.Autostart = autostart == "true"
	}
	if seen["AutostartDelay"] {
		delay, err := ParseAutostartDelay(autostartDelay)
		if err != nil {
			return err
		}
		c.AutostartDelay = delay
	}
	return nil
}
