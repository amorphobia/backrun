package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestXMLRoundTrip(t *testing.T) {
	c := Config{
		Description: "存放在 RegistrationInfo", Autostart: true,
		Executable:       `D:\中文 & spaces\demo.exe`,
		Arguments:        []string{"", " ", "a b", "  前后  ", "引号\"'", "end\\", "a b\\", "&", "<", "]]>", "\t\n\r\n", "中文", ""},
		WorkingDirectory: `D:\work`, Stdin: `D:\in`, Stdout: `D:\out`, Stderr: `D:\err`,
		Restart: "on-failure", RestartDelay: "3s",
		LogTimestamp: "both", LogRotate: "online", LogRotateSize: "512KiB", LogRotateInterval: "weekly", LogRotateKeep: "4",
		RestartMaxDelay: "1m", RestartLimit: "3", RestartResetAfter: "120s",
		StopMethod: "ctrl-c", StopTimeout: "1250ms",
	}
	data, err := Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(data, `<Backrun xmlns="urn:backrun:task" version="1">`) || strings.Contains(data, c.Description) || strings.Contains(data, "Autostart") ||
		!strings.Contains(data, "<Stop><Method>ctrl-c</Method><Timeout>1250ms</Timeout></Stop>") {
		t.Fatalf("incorrect task data %q", data)
	}
	c.Description, c.Autostart = "", false
	got, err := Decode(data)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("round trip got %#v, want %#v, error %v", got, c, err)
	}
}

func TestXMLDefaults(t *testing.T) {
	c := Config{Executable: `C:\a.exe`}
	data, err := Encode(c)
	if err != nil || strings.Contains(data, "Restart") || strings.Contains(data, "WorkingDirectory") || strings.Contains(data, "<Stop") || strings.Contains(data, "<Log") {
		t.Fatalf("unexpected defaults %q, error %v", data, err)
	}
	got, err := Decode(data)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("default config %#v, error %v", got, err)
	}
	c.Restart, c.RestartDelay = "always", "5s"
	data, err = Encode(c)
	if err != nil || !strings.Contains(data, "<Restart><Policy>always</Policy><Delay>5s</Delay></Restart>") {
		t.Fatalf("legacy restart config changed: %q, %v", data, err)
	}
	c.RestartDelay = "0s"
	if _, err := Encode(c); err == nil {
		t.Error("invalid delay accepted")
	}
}

func TestXMLPrefixes(t *testing.T) {
	got, err := Decode(`<b:Backrun version="1" xmlns:b="urn:backrun:task">
		<b:Process>
		<b:Executable>C:\demo.exe</b:Executable>
		<b:Arguments><b:Arg/><b:Arg> a<![CDATA[<]]>&amp; </b:Arg></b:Arguments>
		</b:Process>
		</b:Backrun>`)
	if err != nil || !reflect.DeepEqual(got.Arguments, []string{"", " a<& "}) {
		t.Fatalf("arguments %q, error %v", got.Arguments, err)
	}
}

func TestXMLRejectsUnknownOrCorruptData(t *testing.T) {
	const start = `<Backrun xmlns="urn:backrun:task" version="1">`
	const exe = `<Executable>C:\a.exe</Executable>`
	const process = "<Process>" + exe + "</Process>"
	const end = "</Backrun>"
	const good = start + process + end
	for name, data := range map[string]string{
		"empty": "", "missing process": start + end,
		"wrong root": strings.ReplaceAll(good, "Backrun", "Other"),
		"wrapped":    "<Data>" + good + "</Data>", "two roots": good + good,
		"suffix": good + "text", "truncated": start + process,
		"namespace missing":     strings.Replace(good, `xmlns="urn:backrun:task"`, "", 1),
		"namespace wrong":       strings.Replace(good, "urn:backrun:task", "urn:other", 1),
		"nested namespace":      strings.Replace(good, "<Process>", `<Process xmlns="">`, 1),
		"version missing":       strings.Replace(good, `version="1"`, "", 1),
		"version unknown":       strings.Replace(good, `version="1"`, `version="2"`, 1),
		"version repeated":      strings.Replace(good, `version="1"`, `version="1" version="1"`, 1),
		"new attribute":         strings.Replace(good, "<Process>", `<Process future="1">`, 1),
		"new element":           start + process + "<Unknown/>" + end,
		"process repeated":      start + process + process + end,
		"field repeated":        start + "<Process>" + exe + exe + "</Process>" + end,
		"argument outside list": start + "<Process>" + exe + "<Arg/></Process>" + end,
		"nested argument":       start + "<Process>" + exe + "<Arguments><Arg><Arg/></Arg></Arguments></Process>" + end,
		"mixed content":         start + "text" + process + end,
		"empty timestamp":       start + process + "<Log><Timestamp/></Log>" + end,
		"repeated log":          start + process + "<Log/><Log/>" + end,
		"repeated rotate":       start + process + "<Log><Rotate>off</Rotate><Rotate>online</Rotate></Log>" + end,
		"misplaced keep":        start + process + "<RotateKeep>2</RotateKeep>" + end,
		"no rotation condition": start + process + "<Log><Rotate>startup</Rotate><RotateSize>0</RotateSize></Log>" + end,
		"bad executable":        strings.Replace(good, `C:\a.exe`, "relative", 1),
		"empty policy":          start + process + "<Restart><Policy/></Restart>" + end,
		"unknown policy":        start + process + "<Restart><Policy>sometimes</Policy></Restart>" + end,
		"small max delay":       start + process + "<Restart><MaxDelay>2s</MaxDelay></Restart>" + end,
		"repeated limit":        start + process + "<Restart><Limit>3</Limit><Limit>4</Limit></Restart>" + end,
		"misplaced limit":       start + process + "<Limit>3</Limit>" + end,
		"negative limit":        start + process + "<Restart><Limit>-1</Limit></Restart>" + end,
		"empty reset duration":  start + process + "<Restart><ResetAfter/></Restart>" + end,
		"zero reset duration":   start + process + "<Restart><ResetAfter>0s</ResetAfter></Restart>" + end,
		"unknown stop method":   start + process + "<Stop><Method>wm-quit</Method></Stop>" + end,
		"empty stop method":     start + process + "<Stop><Method/></Stop>" + end,
		"zero stop timeout":     start + process + "<Stop><Timeout>0s</Timeout></Stop>" + end,
		"repeated stop":         start + process + "<Stop/><Stop/>" + end,
		"repeated timeout":      start + process + "<Stop><Timeout>1s</Timeout><Timeout>2s</Timeout></Stop>" + end,
		"misplaced method":      start + process + "<Restart><Method>ctrl-c</Method></Restart>" + end,
		"directive":             "<!DOCTYPE Backrun>" + good,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode(data); err == nil {
				t.Fatalf("invalid data accepted %q", data)
			}
		})
	}
}
