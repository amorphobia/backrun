package scheduler

import (
	"strings"
	"testing"
	"time"
)

func TestLogonDelay(t *testing.T) {
	for raw, seconds := range map[string]int{
		"": 0, "PT0S": 0, "PT60S": 60, "PT1M": 60, "PT1M30S": 90,
		"PT1H0M20S": 3620, "PT1H20S": 3620, "P1D": 86400,
		"P1DT3H2M1S": 97321, "P0DT0H0M1.000S": 1,
	} {
		d, err := parseLogonDelay(raw)
		if err != nil || d != time.Duration(seconds)*time.Second {
			t.Errorf("%q: %v, %v", raw, d, err)
		}
	}
	for _, raw := range []string{"P", "PT", "P1DT", "P1Y", "P1M", "PT-1S", "PT1.5S", "PT1M1M", "PT5", "30s", "PT9223372037S", "P106751DT23H47M17S", "PT999999999999999999999999999999H"} {
		if _, err := parseLogonDelay(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestDisabledLogonDelay(t *testing.T) {
	doc := strings.Replace(fixtureXML, "<Enabled>true</Enabled>", "<Enabled>false</Enabled><Delay>PT90S</Delay>", 1)
	read := func(raw string) (Task, error) {
		return parseDefinition(fixturePath, fixtureName, fixtureSID, raw, fixtureData)
	}
	a, err := read(doc)
	if err != nil || !a.HasLogon || a.Config.Autostart || a.Config.AutostartDelay != 90*time.Second {
		t.Fatalf("lost a disabled trigger: %+v, %v", a, err)
	}
	b, err := read(strings.Replace(doc, "PT90S", "PT1M30S", 1))
	if err != nil || !a.SameDefinition(b) {
		t.Fatalf("equivalent delays did not compare equal: %v", err)
	}
	b.Config.AutostartDelay++
	if a.SameDefinition(b) {
		t.Fatal("ignored a change to the saved delay")
	}
	if _, err := read(strings.Replace(doc, "PT90S", "not-a-duration", 1)); err == nil {
		t.Fatal("accepted corrupt logon delay")
	}
}
