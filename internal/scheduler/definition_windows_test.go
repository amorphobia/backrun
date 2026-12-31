package scheduler

import (
	"slices"
	"strings"
	"testing"
)

// Use synthetic SID strings throughout so no case needs account resolution.
// COM returns a decoded BSTR with the UTF-16 declaration still attached and
// exposes the contents of the Data CDATA section separately.
const (
	fixtureSID     = `S-1-5-21-111111111-222222222-333333333-1001`
	fixtureOther   = `S-1-5-21-111111111-222222222-333333333-1002`
	fixtureName    = `备份 Worker`
	fixturePath    = `\Backrun\备份 Worker`
	fixtureCommand = `D:\中文 路径\改名后的程序.exe`
	fixtureData    = `<Backrun xmlns="urn:backrun:task" version="1">
  <Process>
    <Executable>D:\后台 应用\worker.exe</Executable>
    <Arguments><Arg></Arg><Arg>a b</Arg><Arg>&lt;中文&amp;</Arg></Arguments>
  </Process>
</Backrun>`
	fixtureTrigger = `<LogonTrigger><Enabled>true</Enabled><UserId>` + fixtureSID + `</UserId></LogonTrigger>`
	fixtureExec    = `<Exec><Command>` + fixtureCommand + `</Command><Arguments>run "备份 Worker"</Arguments></Exec>`
	fixtureXML     = `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.3" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Source>Backrun</Source><Description>说明 &amp; 备注</Description></RegistrationInfo>
  <Triggers>` + fixtureTrigger + `</Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>` + fixtureSID + `</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings><MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy><ExecutionTimeLimit>PT0S</ExecutionTimeLimit></Settings>
  <Data><![CDATA[` + fixtureData + `]]></Data>
  <Actions Context="Author">` + fixtureExec + `</Actions>
</Task>`
)

func TestParseDefinition(t *testing.T) {
	implicitDefaults := strings.NewReplacer(
		"<Enabled>true</Enabled>", "",
		"<RunLevel>LeastPrivilege</RunLevel>", "",
		"<MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>", "",
	).Replace(fixtureXML)
	for _, tc := range []struct {
		name, doc string
		autostart bool
	}{
		{"logon", fixtureXML, true},
		{"implicit defaults", implicitDefaults, true},
		{"disabled trigger", strings.Replace(fixtureXML, "<Enabled>true", "<Enabled>false", 1), false},
		{"manual only", strings.Replace(fixtureXML, "<Triggers>"+fixtureTrigger+"</Triggers>", "", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task, err := parseDefinition(strings.ToLower(fixturePath), fixtureName, fixtureSID, tc.doc, fixtureData)
			if err != nil {
				t.Fatal(err)
			}
			c := task.Config
			if task.Name != fixtureName || task.Command != fixtureCommand ||
				c.Autostart != tc.autostart || c.Description != "说明 & 备注" ||
				c.Executable != `D:\后台 应用\worker.exe` || !slices.Equal(c.Arguments, []string{"", "a b", "<中文&"}) {
				t.Fatalf("incorrect registration: %+v", task)
			}
		})
	}
}

func TestAllowStartOnDemand(t *testing.T) {
	base, err := parseDefinition(fixturePath, fixtureName, fixtureSID, fixtureXML, fixtureData)
	if err != nil || base.DemandStartDisabled {
		t.Fatalf("implicit demand start: %+v, %v", base, err)
	}
	for _, value := range []string{"true", "1", "false", "0"} {
		doc := strings.Replace(fixtureXML, "</Settings>", "<AllowStartOnDemand>"+value+"</AllowStartOnDemand></Settings>", 1)
		task, err := parseDefinition(fixturePath, fixtureName, fixtureSID, doc, fixtureData)
		disabled := value == "false" || value == "0"
		if err != nil || task.DemandStartDisabled != disabled || task.SameDefinition(base) == disabled || !task.Config.Autostart {
			t.Errorf("AllowStartOnDemand=%s: %+v, %v", value, task, err)
		}
	}
}

func TestRejectForeignTaskLocation(t *testing.T) {
	for _, path := range []string{`\Other\备份 Worker`, `\Backrun\Nested\备份 Worker`, `\Backrun\其他名称`} {
		if _, err := parseDefinition(path, fixtureName, fixtureSID, fixtureXML, fixtureData); err == nil {
			t.Errorf("accepted foreign task path %q", path)
		}
	}
}

func TestActionWithLeadingDash(t *testing.T) {
	for _, name := range []string{"-h", "--help", "--", "-测试 Worker"} {
		args := actionArgs(name)
		if !strings.HasPrefix(args, "run -- ") {
			t.Fatalf("ambiguous action: %q", args)
		}
		doc := strings.Replace(fixtureXML, `run "备份 Worker"`, args, 1)
		got, err := parseDefinition(folderPath+"\\"+name, name, fixtureSID, doc, fixtureData)
		if err != nil || got.Name != name {
			t.Fatalf("name %q: %+v, %v", name, got, err)
		}
	}
}

func TestRejectConflictingDefinition(t *testing.T) {
	const principal = `<Principal id="Author">`
	const principalUser = principal + "\n      <UserId>"
	const triggerUser = `<UserId>` + fixtureSID + `</UserId></LogonTrigger>`
	const taskNamespace = `http://schemas.microsoft.com/windows/2004/02/mit/task`
	for _, tc := range []struct {
		name, before, after string
	}{
		{"truncated task XML", "</Task>", ""},
		{"foreign task schema", taskNamespace, "urn:other"},
		{"wrong source", "<Source>Backrun</Source>", "<Source>Other</Source>"},
		{"missing source", "<Source>Backrun</Source>", ""},
		{"other principal", principalUser + fixtureSID, principalUser + fixtureOther},
		{"missing user", principalUser + fixtureSID + "</UserId>", principal},
		{"extra principal", "</Principals>", "<Principal/></Principals>"},
		{"foreign principal namespace", principal, `<Principal xmlns="urn:other">`},
		{"stored password", "InteractiveToken", "Password"},
		{"elevated principal", "LeastPrivilege", "HighestAvailable"},
		{"missing action", fixtureExec, ""},
		{"extra action", fixtureExec, fixtureExec + fixtureExec},
		{"non-exec action", fixtureExec, `<ComHandler><ClassId>{00000000-0000-0000-0000-000000000000}</ClassId></ComHandler>`},
		{"foreign action namespace", "<Exec>", `<Exec xmlns="urn:other">`},
		{"relative supervisor path", fixtureCommand, "backrun.exe"},
		{"wrong command", `run "备份 Worker"`, `start "备份 Worker"`},
		{"wrong task name", `run "备份 Worker"`, `run "其他 Worker"`},
		{"unquoted name", `run "备份 Worker"`, `run 备份 Worker`},
		{"extra supervisor arguments", `run "备份 Worker"`, `run "备份 Worker" --extra`},
		{"parallel instances", "IgnoreNew", "Parallel"},
		{"scheduler restart", "</Settings>", "<RestartOnFailure><Interval>PT1M</Interval><Count>3</Count></RestartOnFailure></Settings>"},
		{"foreign trigger namespace", "<LogonTrigger>", `<LogonTrigger xmlns="urn:other">`},
		{"another user's logon", triggerUser, "<UserId>" + fixtureOther + "</UserId></LogonTrigger>"},
		{"all users logon", triggerUser, "</LogonTrigger>"},
		{"additional trigger", fixtureTrigger, fixtureTrigger + "<BootTrigger/>"},
		{"non-logon trigger", fixtureTrigger, "<BootTrigger/>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if strings.Count(fixtureXML, tc.before) != 1 {
				t.Fatalf("fixture does not have one occurrence of %q", tc.before)
			}
			doc := strings.Replace(fixtureXML, tc.before, tc.after, 1)
			if _, err := parseDefinition(fixturePath, fixtureName, fixtureSID, doc, fixtureData); err == nil {
				t.Fatal("unexpectedly accepted conflicting definition")
			}
		})
	}
}

func TestRejectInvalidTaskData(t *testing.T) {
	// A valid outer task cannot substitute for validation of ITaskDefinition.Data.
	for name, data := range map[string]string{
		"missing":             "",
		"truncated":           "<Backrun",
		"unknown version":     strings.Replace(fixtureData, `version="1"`, `version="2"`, 1),
		"foreign namespace":   strings.Replace(fixtureData, "urn:backrun:task", "urn:other", 1),
		"other application":   strings.ReplaceAll(fixtureData, "Backrun", "Other"),
		"relative executable": strings.Replace(fixtureData, `D:\后台 应用\worker.exe`, "worker.exe", 1),
		"extra field":         strings.Replace(fixtureData, "</Process>", "<Future/></Process>", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseDefinition(fixturePath, fixtureName, fixtureSID, fixtureXML, data); err == nil {
				t.Fatal("unexpectedly accepted invalid Data")
			}
		})
	}
}
