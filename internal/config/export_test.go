package config

import (
	"bytes"
	"encoding/xml"
	"reflect"
	"strings"
	"testing"
)

const (
	exportStart = `<BackrunTask xmlns="urn:backrun:export" version="1">`
	exportEnd   = `</BackrunTask>`
)

func TestExportRoundTrip(t *testing.T) {
	const name = "任务 & 𠮷"
	for _, want := range []Config{
		{Executable: `D:\worker.exe`},
		{Executable: `D:\worker.exe`, RestartLimit: "2"},
		{Executable: `D:\worker.exe`, RestartMaxDelay: "50s"},
		{Executable: `D:\worker.exe`, RestartResetAfter: "20s"},
		{Executable: `D:\worker.exe`, StopMethod: "ctrl-c"},
		{Executable: `D:\worker.exe`, StopTimeout: "250ms"},
		{Executable: `D:\worker.exe`, StopMethod: "force", StopTimeout: "1m30s"},
		{
			Description: "  说明 & <测试>\r\n尾部 ", Autostart: true,
			Executable: `D:\测试 & 工具\worker.exe`, WorkingDirectory: `D:\测试 目录`,
			Arguments: []string{"", "  前后  ", "引号\"'", "end\\", "]]>", "\t\n\r\n", "中文", ""},
			Stdin:     `C:\files\in`, Stdout: `C:\files\out`, Stderr: `\\.\NUL`,
			Restart: "on-failure", RestartDelay: "5000ms",
			LogTimestamp: "stdout", LogRotate: "startup", LogRotateSize: "0", LogRotateInterval: "daily", LogRotateKeep: "5",
			RestartMaxDelay: "2m", RestartLimit: "5", RestartResetAfter: "10m",
			Environment: []EnvVar{
				{Name: "A", Value: "  x=y 中文\t\r\n&<  "}, {Name: "B"},
				{Name: "Path", Value: `D:\bin;%PATH%`, Expand: true}, {Name: "Proxy", Unset: true},
			},
		},
	} {
		data, err := EncodeExport(name, want)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(data, []byte(xml.Header+exportStart+"\n  <Name>任务 &amp; 𠮷</Name>")) ||
			!bytes.HasSuffix(data, []byte(exportEnd+"\n")) {
			t.Errorf("unexpected XML formatting: %s", data)
		}
		if _, err := Decode(string(data)); err == nil {
			t.Error("accepted an export as scheduler data")
		}
		gotName, got, err := DecodeExport(data, `C:\elsewhere`)
		if err != nil || gotName != name || !reflect.DeepEqual(got, want) {
			t.Fatalf("export round trip: %q, %+v, %v", gotName, got, err)
		}
		again, err := EncodeExport(gotName, got)
		if err != nil || !bytes.Equal(data, again) {
			t.Fatalf("changed XML after import: %s, %v", again, err)
		}
	}
}

func TestImportPaths(t *testing.T) {
	data := "\uFEFF" + `<?xml version = '1.0' encoding = "utf-8" standalone='yes'?>
		<!-- relative to the XML file or stdin's working directory -->
		<b:BackrunTask xmlns:b="urn:backrun:export" version="1" xmlns="urn:backrun:export">
		  <Name>demo</Name>
		  <Description/>
		  <Process>
		    <Executable>.\bin\app.exe</Executable>
		    <Arguments><Arg/><Arg>../config</Arg><Arg> <![CDATA[<x>]]> </Arg></Arguments>
		    <WorkingDirectory>.</WorkingDirectory>
		    <Stdin>../in.txt</Stdin>
		    <Stdout>logs/出.txt</Stdout>
		    <Stderr>nul</Stderr>
		  </Process>
		  <Log><Rotate>online</Rotate><RotateInterval>1mo</RotateInterval></Log>
		  <Environment><Variable name="DIR">.\logs</Variable></Environment>
		</b:BackrunTask>`
	name, got, err := DecodeExport([]byte(data), `D:\apps\测试`)
	want := Config{
		Executable: `D:\apps\测试\bin\app.exe`, WorkingDirectory: `D:\apps\测试`,
		Arguments: []string{"", "../config", " <x> "},
		Stdin:     `D:\apps\in.txt`, Stdout: `D:\apps\测试\logs\出.txt`,
		Environment: []EnvVar{{Name: "DIR", Value: `.\logs`}},
		LogRotate:   "online", LogRotateInterval: "monthly",
	}
	if err != nil || name != "demo" || !reflect.DeepEqual(got, want) {
		t.Fatalf("relative import: %q, %+v, %v", name, got, err)
	}
}

func TestExportValidation(t *testing.T) {
	if _, err := EncodeExport("bad/name", Config{Executable: `C:\a.exe`}); err == nil {
		t.Fatal("exported invalid task name")
	}
	if _, err := EncodeExport("demo", Config{Executable: "relative"}); err == nil {
		t.Fatal("exported invalid saved configuration")
	}
	const name = `<Name>demo</Name>`
	const process = `<Process><Executable>app.exe</Executable></Process>`
	const good = exportStart + name + process + exportEnd
	if _, _, err := DecodeExport([]byte(good), "."); err == nil {
		t.Fatal("accepted a relative base directory")
	}
	for label, input := range map[string]string{
		"native":        `<Task xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task"/>`,
		"task data":     `<Backrun xmlns="urn:backrun:task" version="1">` + process + `</Backrun>`,
		"namespace":     strings.Replace(good, "urn:backrun:export", "urn:backrun:task", 1),
		"version":       strings.Replace(good, `version="1"`, `version="2"`, 1),
		"no name":       exportStart + process + exportEnd,
		"invalid name":  strings.Replace(good, "demo", "bad/name", 1),
		"repeated name": exportStart + name + name + process + exportEnd,
		"no process":    exportStart + name + exportEnd,
		"boolean":       exportStart + name + process + "<Autostart>1</Autostart>" + exportEnd,
		"unknown":       exportStart + name + process + "<SECRET/>" + exportEnd,
		"max delay":     exportStart + name + process + "<Restart><MaxDelay>2s</MaxDelay></Restart>" + exportEnd,
		"bad limit":     exportStart + name + process + "<Restart><Limit>SECRET</Limit></Restart>" + exportEnd,
		"bad method":    exportStart + name + process + "<Stop><Method>SECRET</Method></Stop>" + exportEnd,
		"bad timeout":   exportStart + name + process + "<Stop><Timeout>-10s</Timeout></Stop>" + exportEnd,
		"bad log size":  exportStart + name + process + "<Log><RotateSize>SECRET</RotateSize></Log>" + exportEnd,
		"bad rule":      exportStart + name + process + `<Environment><Unset name="A">SECRET</Unset></Environment>` + exportEnd,
		"multiple":      good + good,
		"mixed":         good + "SECRET",
		"drive":         strings.Replace(good, "app.exe", `D:app.exe`, 1),
		"rooted":        strings.Replace(good, "app.exe", `\app.exe`, 1),
		"blank path":    strings.Replace(good, "app.exe", " ", 1),
		"invalid path":  strings.Replace(good, "app.exe", `*SECRET\..\app.exe`, 1),
		"invalid utf8":  "<!--\xff-->" + good,
		"utf16":         `<?xml version="1.0" encoding = 'UTF-16'?>` + good,
		"two headers":   xml.Header + xml.Header + good,
		"directive":     `<?SECRET foo?>` + good,
		"doctype":       `<!DOCTYPE BackrunTask [<!ENTITY x "SECRET">]>` + good,
		"entity":        strings.Replace(good, "demo", "&SECRET;", 1),
	} {
		t.Run(label, func(t *testing.T) {
			if _, _, err := DecodeExport([]byte(input), `C:\base`); err == nil || strings.Contains(err.Error(), "SECRET") {
				t.Fatalf("invalid input accepted or disclosed: %v", err)
			}
		})
	}
}
