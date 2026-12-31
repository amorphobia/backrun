package cli

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/i18n"
)

type fakeManager struct {
	*core.Service
	results  []core.RepairResult
	warnings []error
	err      error
	close    func()
}

func (s *fakeManager) Close() {
	if s.close != nil {
		s.close()
	}
}

func (s *fakeManager) Repair(string, bool, bool) ([]core.RepairResult, []error, error) {
	return s.results, s.warnings, s.err
}

func (s *fakeManager) Control(string, string) (string, error) { return "ok", s.err }
func (s *fakeManager) Add(string, config.Config) error        { return s.err }
func (s *fakeManager) Remove(string) error                    { return s.err }

func TestServiceCommand(t *testing.T) {
	for _, tc := range []struct {
		r    Request
		want string
	}{
		{Request{Command: "repair"}, "repair"},
		{Request{Command: "repair", DryRun: true}, "repair-preview"},
		{Request{Command: "stop", Force: true}, "force-stop"},
		{Request{Command: "restart", Force: true}, "restart"},
	} {
		if got := tc.r.serviceCommand(); got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc.r, got, tc.want)
		}
	}
}

func TestManageReleasesLocksBeforeOutput(t *testing.T) {
	for _, command := range []string{"start", "restart", "repair", "repair-warning"} {
		t.Run(command, func(t *testing.T) {
			reader, writer := io.Pipe()
			defer reader.Close()
			var out, diag io.Writer = writer, io.Discard
			r := Request{Command: command, Name: "demo"}
			s := &fakeManager{results: []core.RepairResult{{Name: "demo", Message: "ok"}}}
			if command == "repair-warning" {
				r.Command = "repair"
				s.warnings = []error{errors.New("skipped")}
				out, diag = io.Discard, writer
			}

			var management, retry sync.Mutex
			management.Lock()
			if r.Command != "repair" {
				retry.Lock()
			}
			s.close = func() {
				management.Unlock()
				if r.Command != "repair" {
					retry.Unlock()
				}
			}
			go func() { writer.CloseWithError(manage(s, r, out, diag)) }()
			// A synchronous pipe keeps Write blocked until the rest is read.
			if _, err := reader.Read(make([]byte, 1)); err != nil {
				t.Fatal(err)
			}
			if !management.TryLock() {
				t.Error("management lock held while writing")
			} else {
				management.Unlock()
			}
			if r.Command != "repair" {
				if !retry.TryLock() {
					t.Error("retry lock held while writing")
				} else {
					retry.Unlock()
				}
			}
			if _, err := io.Copy(io.Discard, reader); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestManageClosedPipe(t *testing.T) {
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	s := &fakeManager{}
	for _, command := range []string{"add", "remove", "start", "stop", "restart"} {
		err := manage(s, Request{Command: command, Name: "demo"}, writer, io.Discard)
		if !errors.Is(err, io.ErrClosedPipe) || !strings.Contains(err.Error(), "操作已成功") {
			t.Errorf("%s: %v", command, err)
		}
	}
	s.err = errors.New("control failed")
	if err := manage(s, Request{Command: "start"}, writer, io.Discard); err != s.err {
		t.Errorf("reported success after operation failure: %v", err)
	}
	s.err = nil
	for _, dryRun := range []bool{true, false} {
		for _, results := range [][]core.RepairResult{nil, {{Name: "demo", Message: "ok"}}} {
			s.results = results
			err := manage(s, Request{Command: "repair", DryRun: dryRun}, writer, io.Discard)
			wantNotice := !dryRun && len(results) != 0
			if !errors.Is(err, io.ErrClosedPipe) || strings.Contains(err.Error(), "修复操作已结束") != wantNotice {
				t.Errorf("dryRun=%t, results=%v: %v", dryRun, results, err)
			}
		}
	}
}

type partialWriter struct {
	calls int
	err   error
}

func (w *partialWriter) Write([]byte) (int, error) {
	w.calls++
	return 1, w.err
}

func TestRepairKeepsOperationAndWriteErrors(t *testing.T) {
	i18n.Set("en-US")
	defer i18n.Set("zh-CN")
	first, last := errors.New("first error"), errors.New("last error")
	s := &fakeManager{
		results: []core.RepairResult{
			{Name: "A", Err: first}, {Name: "B", Message: "ok"},
			{Name: "C", Message: "ok"}, {Name: "D", Err: last},
		},
		warnings: []error{errors.New("skip 1"), errors.New("skip 2")},
	}
	r := Request{Command: "repair"}
	var out, diag bytes.Buffer
	err := manage(s, r, &out, &diag)
	if err == nil || err.Error() != "A: first error\nD: last error" || out.String() != "B: ok\nC: ok\n" ||
		diag.String() != "Skipped: skip 1\nSkipped: skip 2\n" {
		t.Fatalf("stdout=%q stderr=%q err=%v", out.String(), diag.String(), err)
	}
	stdout, stderr := &partialWriter{err: errors.New("stdout failed")}, &partialWriter{err: errors.New("stderr failed")}
	err = manage(s, r, stdout, stderr)
	for _, want := range []error{first, last, stdout.err, stderr.err} {
		if !errors.Is(err, want) {
			t.Errorf("lost %v in %v", want, err)
		}
	}
	if stdout.calls != 1 || stderr.calls != 1 || err == nil || !strings.Contains(err.Error(), "Repair finished") {
		t.Errorf("stdout calls=%d stderr calls=%d err=%v", stdout.calls, stderr.calls, err)
	}
}
