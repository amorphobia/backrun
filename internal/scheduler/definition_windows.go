package scheduler

import (
	"encoding/xml"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
	"golang.org/x/sys/windows"
)

// Read identity from the scheduler's own task XML. The Automation UserId
// properties may resolve SIDs to account names, even on the very first read.
type definition struct {
	XMLName     xml.Name `xml:"http://schemas.microsoft.com/windows/2004/02/mit/task Task"`
	Source      string   `xml:"RegistrationInfo>Source"`
	Description string   `xml:"RegistrationInfo>Description"`
	Principals  []struct {
		XMLName             xml.Name
		UserID              string `xml:"UserId"`
		LogonType, RunLevel string
	} `xml:"Principals>Principal"`
	Actions struct {
		Items []struct {
			XMLName            xml.Name
			Command, Arguments string
		} `xml:",any"`
	}
	Triggers struct {
		Items []struct {
			XMLName xml.Name
			Enabled *bool
			Delay   string
			UserID  string `xml:"UserId"`
		} `xml:",any"`
	}
	Settings struct {
		MultipleInstancesPolicy string
		AllowStartOnDemand      *bool
		RestartOnFailure        *struct{}
	}
}

// TaskPath returns the registered path for a Backrun task name.
func TaskPath(name string) string { return folderPath + "\\" + name }

func actionArgs(name string) string {
	// A name such as "-h" must remain an operand of the internal command.
	if strings.HasPrefix(name, "-") {
		return "run -- " + windows.EscapeArg(name)
	}
	return "run " + windows.EscapeArg(name)
}

func matchesSID(account, sid string) bool {
	if account == sid {
		return true
	}
	if account == "" || strings.HasPrefix(account, "S-1-") {
		return false
	}
	resolved, _, _, err := windows.LookupSID("", account)
	return err == nil && resolved.String() == sid
}

func parseDefinition(path, name, sid, taskXML, data string) (Task, error) {
	var t Task
	if err := config.ValidateName(name); err != nil {
		return t, err
	}
	if !strings.EqualFold(path, TaskPath(name)) {
		return t, errors.New(i18n.Text().AppTaskPathMismatch)
	}
	// The BSTR is already decoded. Discard only the UTF-16 declaration.
	if strings.HasPrefix(taskXML, "<?xml ") {
		_, taskXML, _ = strings.Cut(taskXML, "?>")
	}
	var d definition
	if err := xml.Unmarshal([]byte(taskXML), &d); err != nil {
		return t, errors.New(i18n.Text().AppTaskXML)
	}
	if d.Source != "Backrun" || len(d.Principals) != 1 {
		return t, errors.New(i18n.Text().AppTaskSource)
	}
	p := d.Principals[0]
	if p.XMLName.Space != d.XMLName.Space || !matchesSID(p.UserID, sid) || p.LogonType != "InteractiveToken" || (p.RunLevel != "" && p.RunLevel != "LeastPrivilege") {
		return t, errors.New(i18n.Text().AppTaskPrincipal)
	}
	if len(d.Actions.Items) != 1 {
		return t, errors.New(i18n.Text().AppTaskActionCount)
	}
	a := d.Actions.Items[0]
	// GetTask echoes the casing of its argument in Name and Path. The action
	// retains the registered spelling, even when the lookup was lower-case.
	prefix := "run "
	if strings.HasPrefix(name, "-") && strings.EqualFold(a.Arguments, actionArgs(name)) {
		prefix = "run -- "
	}
	operand, ok := strings.CutPrefix(a.Arguments, prefix)
	if a.XMLName.Space != d.XMLName.Space || a.XMLName.Local != "Exec" || !filepath.IsAbs(a.Command) ||
		!ok || !strings.EqualFold(operand, windows.EscapeArg(name)) {
		return t, errors.New(i18n.Text().AppTaskAction)
	}
	name = strings.Trim(operand, "\"")
	if d.Settings.RestartOnFailure != nil || (d.Settings.MultipleInstancesPolicy != "" && d.Settings.MultipleInstancesPolicy != "IgnoreNew") {
		return t, errors.New(i18n.Text().AppTaskRetry)
	}
	c, err := config.Decode(data)
	if err != nil {
		return t, fmt.Errorf(i18n.Text().AppTaskData, err)
	}
	c.Description = d.Description
	if len(d.Triggers.Items) > 1 {
		return t, errors.New(i18n.Text().AppTaskTriggers)
	}
	if len(d.Triggers.Items) == 1 {
		tr := d.Triggers.Items[0]
		if tr.XMLName.Space != d.XMLName.Space || tr.XMLName.Local != "LogonTrigger" || !matchesSID(tr.UserID, sid) {
			return t, errors.New(i18n.Text().AppTaskUser)
		}
		c.Autostart = tr.Enabled == nil || *tr.Enabled
		c.AutostartDelay, err = parseLogonDelay(tr.Delay)
		if err != nil {
			return t, err
		}
	}
	// The XML counterpart of ITaskSettings.AllowDemandStart defaults to true.
	allow := d.Settings.AllowStartOnDemand
	return Task{
		Name: name, Command: a.Command, Config: c, HasLogon: len(d.Triggers.Items) == 1,
		DemandStartDisabled: allow != nil && !*allow,
	}, nil
}
