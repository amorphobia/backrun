package config

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

const taskNamespace = "urn:backrun:task"

type processXML struct {
	Executable       string
	Arguments        []string `xml:"Arguments>Arg"`
	WorkingDirectory string   `xml:",omitempty"`
	Stdin            string   `xml:",omitempty"`
	Stdout           string   `xml:",omitempty"`
	Stderr           string   `xml:",omitempty"`
}

type restartXML struct {
	Policy string `xml:",omitempty"`
	Delay  string `xml:",omitempty"`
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
	doc := struct {
		XMLName     xml.Name
		Version     string `xml:"version,attr"`
		Process     processXML
		Restart     *restartXML     `xml:",omitempty"`
		Environment *environmentXML `xml:",omitempty"`
	}{
		XMLName: xml.Name{Space: taskNamespace, Local: "Backrun"},
		Version: "1",
		Process: processXML{
			Executable: c.Executable, Arguments: c.Arguments,
			WorkingDirectory: c.WorkingDirectory,
			Stdin:            c.Stdin, Stdout: c.Stdout, Stderr: c.Stderr,
		},
	}
	if c.Restart != "" || c.RestartDelay != "" {
		doc.Restart = &restartXML{Policy: c.Restart, Delay: c.RestartDelay}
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
	b, err := xml.Marshal(doc)
	return string(b), err
}

// Every v1 element has a unique parent. Arguments and Environment are lists.
var children = map[string][]string{
	"":            {"Backrun"},
	"Backrun":     {"Process", "Restart", "Environment"},
	"Process":     {"Executable", "Arguments", "WorkingDirectory", "Stdin", "Stdout", "Stderr"},
	"Arguments":   {"Arg"},
	"Restart":     {"Policy", "Delay"},
	"Environment": {"Variable", "Unset"},
}

func (c *Config) readAttributes(start xml.StartElement) error {
	if start.Name.Space != taskNamespace {
		return errors.New("Backrun XML 命名空间不匹配")
	}
	tag := start.Name.Local
	isRule := tag == "Variable" || tag == "Unset"
	v := EnvVar{Unset: tag == "Unset"}
	seen := make(map[xml.Name]bool)
	version := xml.Name{Local: "version"}
	for _, a := range start.Attr {
		if seen[a.Name] {
			return errors.New("Backrun XML 属性重复")
		}
		seen[a.Name] = true
		switch {
		case a.Name.Space == "xmlns" || a.Name == (xml.Name{Local: "xmlns"}):
			// Namespace declarations have already been resolved by Decoder.
		case tag == "Backrun" && a.Name == version:
			if a.Value != "1" {
				return errors.New("不支持的 Backrun 配置版本")
			}
		case isRule && a.Name == (xml.Name{Local: "name"}):
			v.Name = a.Value
		case tag == "Variable" && a.Name == (xml.Name{Local: "expand"}):
			if a.Value != "true" && a.Value != "false" {
				return errors.New("环境变量的 expand 属性仅支持 true 或 false")
			}
			v.Expand = a.Value == "true"
		default:
			return errors.New("Backrun XML 含有未知属性")
		}
	}
	if tag == "Backrun" && !seen[version] {
		return errors.New("缺少 Backrun 配置版本")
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
	var c Config
	values := map[string]*string{
		"Executable": &c.Executable, "WorkingDirectory": &c.WorkingDirectory,
		"Stdin": &c.Stdin, "Stdout": &c.Stdout, "Stderr": &c.Stderr,
		"Policy": &c.Restart, "Delay": &c.RestartDelay,
	}
	d := xml.NewDecoder(strings.NewReader(data))
	stack := []string{""}
	seen := make(map[string]bool)
	var text strings.Builder
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			// Decoder errors may contain malformed input, including secrets.
			line, column := d.InputPos()
			return Config{}, fmt.Errorf("Backrun XML 无效（第 %d 行，第 %d 列）", line, column)
		}
		parent := stack[len(stack)-1]
		switch t := token.(type) {
		case xml.StartElement:
			key := t.Name.Local
			if !slices.Contains(children[parent], key) || (seen[key] && parent != "Arguments" && parent != "Environment") {
				return Config{}, errors.New("Backrun XML 元素未知、重复或位置无效")
			}
			if err := c.readAttributes(t); err != nil {
				return Config{}, err
			}
			seen[key] = true
			stack = append(stack, key)
		case xml.CharData:
			if parent == "Arg" || parent == "Variable" || values[parent] != nil {
				text.Write(t)
			} else if parent == "Unset" || strings.Trim(string(t), " \t\r\n") != "" {
				return Config{}, errors.New("Backrun XML 容器含有意外文本")
			}
		case xml.EndElement:
			if parent == "Arg" {
				c.Arguments = append(c.Arguments, text.String())
			} else if parent == "Variable" {
				c.Environment[len(c.Environment)-1].Value = text.String()
			} else if value := values[parent]; value != nil {
				if text.Len() == 0 {
					return Config{}, fmt.Errorf("Backrun XML 元素 %s 不能为空", parent)
				}
				*value = text.String()
			}
			text.Reset()
			stack = stack[:len(stack)-1]
		case xml.Comment:
		default:
			return Config{}, errors.New("Backrun XML 不支持指令")
		}
	}
	if !seen["Backrun"] {
		return Config{}, errors.New("缺少 Backrun 配置")
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}
