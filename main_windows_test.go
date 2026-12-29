package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/i18n"
	"golang.org/x/sys/windows"
)

func TestProgramEvents(t *testing.T) {
	for _, tc := range []struct {
		label   string
		failure uint32
		err     error
		ids     []uint32
		code    string
	}{
		{"GUI", eventlog.GUIFailed, nil, []uint32{401, 402}, "0"},
		{"GUI", eventlog.GUIFailed, errors.New("secret"), []uint32{401, 502, 402}, "1"},
		{"CLI import", eventlog.CLIFailed, fmt.Errorf("secret: %w", windows.ERROR_FILE_NOT_FOUND), []uint32{401, 501, 402}, "1"},
	} {
		var ids []uint32
		var messages []string
		got := runProgram(tc.label, tc.failure, func() error {
			if !slices.Equal(ids, []uint32{eventlog.ProgramStarted}) {
				t.Fatal("missing start event", ids)
			}
			return tc.err
		}, func(id uint32, message eventlog.Message) error {
			ids = append(ids, id)
			messages = append(messages, message.Text(id))
			return windows.ERROR_ACCESS_DENIED
		})
		if got != tc.err || !slices.Equal(ids, tc.ids) {
			t.Fatalf("%s: got %v, %v", tc.label, got, ids)
		}
		for _, message := range messages {
			if strings.Contains(message, "secret") || !strings.Contains(message, tc.label) {
				t.Fatalf("unexpected message %q", message)
			}
		}
		if !strings.HasSuffix(messages[len(messages)-1], "退出码 "+tc.code) {
			t.Error(messages)
		}
	}
}

func TestSelectLanguage(t *testing.T) {
	defer i18n.Set("zh-CN")
	preferred := func() string { return "zh-CN" }
	for _, tc := range []struct {
		args, env, remaining string
		english, invalid     bool
	}{
		{"", "", "", false, false},
		{"--lang en", "", "", true, false},
		{"--lang=en-US help", "zh-CN", "help", true, false},
		{"-L zh status demo", "en", "status demo", false, false},
		{"-L=zh-Hans -h", "en", "-h", false, false},
		{"version", "en-GB", "version", true, false},
		{"version", "invalid", "version", false, false},
		{"set demo arguments -- --lang en", "zh", "set demo arguments -- --lang en", false, false},
		{"run -- --lang", "", "run -- --lang", false, false},
		{"--lang", "", "", false, true},
		{"-L --help", "en", "", true, true},
		{"--lang= --help", "", "", false, true},
		{"--lang de-DE help", "", "", false, true},
		{"--lang en -L zh", "", "", true, true},
	} {
		tail, err := selectLanguage(strings.Fields(tc.args), tc.env, preferred)
		if (err != nil) != tc.invalid || strings.Join(tail, " ") != tc.remaining || (i18n.Text() == i18n.English()) != tc.english {
			t.Errorf("%+v: tail %q, English %t, error %v", tc, tail, i18n.Text() == i18n.English(), err)
		}
	}
}
