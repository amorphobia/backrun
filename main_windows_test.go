package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amorphobia/backrun/internal/eventlog"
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
		}, func(id uint32, message string) error {
			ids = append(ids, id)
			messages = append(messages, message)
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
