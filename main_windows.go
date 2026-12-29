package main

//go:generate go run ./internal/i18n/cmd/catalog
//go:generate go run ./assets/generate.go

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/amorphobia/backrun/internal/cli"
	"github.com/amorphobia/backrun/internal/console"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/desktop"
	"github.com/amorphobia/backrun/internal/eventlog"
	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/amorphobia/backrun/internal/version"
)

func main() {
	os.Exit(entry(os.Args[1:]))
}

// Consume only leading language options. Task names, setting values and
// arguments after a subcommand must be passed to the CLI unchanged.
func selectLanguage(args []string, env string, preferred func() string) ([]string, error) {
	locale := i18n.Match(env)
	if locale == "" {
		locale = preferred()
	}
	explicit := false
	for len(args) > 0 {
		option, value, inline := strings.Cut(args[0], "=")
		if option != "--lang" && option != "-L" {
			break
		}
		args = args[1:]
		if explicit {
			i18n.Set(locale)
			return nil, errors.New(i18n.Text().LanguageRepeated)
		}
		if !inline && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			value, args = args[0], args[1:]
		}
		matched := i18n.Match(value)
		if matched == "" {
			i18n.Set(locale)
			if value == "" {
				return nil, errors.New(i18n.Text().LanguageMissing)
			}
			return nil, fmt.Errorf(i18n.Text().LanguageUnsupported, value)
		}
		explicit, locale = true, matched
	}
	i18n.Set(locale)
	return args, nil
}

func entry(args []string) int {
	args, langErr := selectLanguage(args, os.Getenv("BACKRUN_LANG"), i18n.Preferred)
	if langErr != nil {
		console.Attach()
		return usageError("", langErr)
	}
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
		return usageError(r.Command, err)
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

func usageError(command string, err error) int {
	// An unknown verb is untrusted input too. Never echo it to the log.
	if command != "events" {
		_ = eventlog.Write(eventlog.CLIFailed, eventlog.ParseFailure())
	}
	fmt.Fprintln(os.Stderr, "Backrun:", err)
	fmt.Fprint(os.Stderr, cli.HelpFor(command))
	return 2
}

// Use only a known command or GUI label. Keep the original error for the
// caller even if the Application channel is unavailable.
func runProgram(label string, failure uint32, run func() error, write func(uint32, eventlog.Message) error) error {
	_ = write(eventlog.ProgramStarted, eventlog.Program(label, 0, nil))
	err := run()
	code := 0
	if err != nil {
		code = 1
		_ = write(failure, eventlog.Program(label, code, err))
	}
	_ = write(eventlog.ProgramExited, eventlog.Program(label, code, nil))
	return err
}
