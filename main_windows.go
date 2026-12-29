package main

//go:generate go run ./assets/generate.go

import (
	"fmt"
	"os"

	"github.com/amorphobia/backrun/internal/cli"
	"github.com/amorphobia/backrun/internal/console"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/desktop"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/version"
)

func main() {
	os.Exit(entry(os.Args[1:]))
}

func entry(args []string) int {
	if len(args) == 0 {
		console.DetachLegacy()
		// Capture the GUI's build even if no tasks are running until after an update.
		version.ExecutableSHA256()
		if err := runProgram("GUI", eventlog.GUIFailed, desktop.Show, eventlog.Write); err != nil {
			return 1
		}
		return 0
	}
	r, err := cli.Parse(args)
	if err == nil && r.Command == "run" && !r.Help {
		console.DetachLegacy()
		version.ExecutableSHA256()
		return int(core.Run(r.Name))
	}
	console.Attach()
	if err != nil {
		// An unknown verb is untrusted input too. Never echo it to the log.
		if r.Command != "events" {
			_ = eventlog.Write(eventlog.CLIFailed, "命令行参数解析失败，退出码 2")
		}
		fmt.Fprintln(os.Stderr, "Backrun:", err)
		fmt.Fprint(os.Stderr, cli.HelpFor(r.Command))
		return 2
	}
	if r.Help {
		if _, err := fmt.Fprint(os.Stdout, cli.HelpFor(r.Command)); err != nil {
			return 1
		}
		return 0
	}
	execute := func() error { return cli.Execute(r, os.Stdin, os.Stdout, os.Stderr) }
	// An inventory check may be polled. A failed task check is a finding,
	// not a new program failure to append on each pass.
	if r.Command == "events" || r.Command == "version" || (r.Command == "check" && r.All) {
		err = execute()
	} else {
		err = runProgram("CLI "+r.Command, eventlog.CLIFailed, execute, eventlog.Write)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Backrun:", err)
		return 1
	}
	return 0
}

// Use only a known command or GUI label. Keep the original error for the
// caller even if the Application channel is unavailable.
func runProgram(label string, failure uint32, run func() error, write func(uint32, string) error) error {
	program := fmt.Sprintf("Backrun %s %s（PID %d）", version.Number, label, os.Getpid())
	_ = write(eventlog.ProgramStarted, program+"已启动")
	err := run()
	code := 0
	if err != nil {
		code = 1
		_ = write(failure, eventlog.FailureText(program+"执行", err))
	}
	_ = write(eventlog.ProgramExited, fmt.Sprintf("%s已退出，退出码 %d", program, code))
	return err
}
