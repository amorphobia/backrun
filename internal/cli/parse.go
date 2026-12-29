// Package cli implements the user-facing syntax and output formats.
package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
)

type Request struct {
	Command, Name, NewName         string
	Key, Value                     string
	Help, JSON, All                bool
	System, Reverse                bool
	Limit                          int
	Stream                         string
	GUI                            bool
	File                           string
	Force, Replace, DryRun, Rebind bool
	Config                         config.Config
	Env                            config.EnvVar
}

// Commands with positional values, notably set, only recognize help before
// the first operand. A value beginning with "-" is still a literal value.
func (r *Request) leadingOptions(cmd *commandHelp, args []string) ([]string, error) {
	// Earlier scheduler actions passed a leading dash in a task name literally.
	if cmd.internal && len(args) == 1 && !helpOption.matches(args[0]) {
		return args, nil
	}
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		arg := args[0]
		args = args[1:]
		if arg == "--" {
			break
		}
		opt, err := cmd.findOption(arg)
		if err != nil {
			return nil, err
		}
		if opt.long == helpOption.long {
			r.Help = true
		}
	}
	return args, nil
}

func Parse(args []string) (Request, error) {
	var r Request
	if len(args) == 0 {
		return r, nil
	}
	if helpOption.matches(args[0]) {
		if len(args) != 1 {
			return r, errors.New(i18n.Text().CLIGlobalHelpExtra)
		}
		r.Help = true
		return r, nil
	}
	if versionOption.matches(args[0]) {
		if len(args) != 1 {
			return r, errors.New(i18n.Text().CLIGlobalVersionExtra)
		}
		return Request{Command: "version"}, nil
	}
	r.Command = args[0]
	cmd := findCommand(r.Command)
	if cmd == nil {
		return r, fmt.Errorf(i18n.Text().CLIUnknownCommand, r.Command)
	}
	switch r.Command {
	case "add":
		err := r.parseAdd(cmd, args[1:])
		return r, err
	case "list", "info", "status", "check", "events", "log", "copy", "rename", "import", "export", "repair", "stop", "restart":
		err := r.parseMixed(cmd, args[1:])
		return r, err
	}
	tail, err := r.leadingOptions(cmd, args[1:])
	if err != nil {
		return r, err
	}
	if r.Help {
		return r, nil
	}
	usage := fmt.Errorf(i18n.Text().CLIInvalidArguments, r.Command)
	switch r.Command {
	case "help":
		if len(tail) == 0 {
			return Request{Help: true}, nil
		}
		if len(tail) != 1 {
			return r, usage
		}
		if findCommand(tail[0]) == nil {
			return r, fmt.Errorf(i18n.Text().CLIUnknownCommand, tail[0])
		}
		return Request{Command: tail[0], Help: true}, nil
	case "version":
		if len(tail) != 0 {
			return r, usage
		}
		return r, nil
	case "get", "set", "reset":
		if len(tail) == 0 {
			return r, usage
		}
		if err := r.parseSetting(tail[1:]); err != nil {
			return r, err
		}
	case "run", "remove", "start":
		if len(tail) != 1 {
			return r, usage
		}
	default:
		return r, fmt.Errorf(i18n.Text().CLIUnknownCommand, r.Command)
	}
	r.Name = tail[0]
	return r, config.ValidateName(r.Name)
}

// parseSetting receives the operands after the task name. A missing env
// name means all rules, but an explicitly empty name must never reset all.
func (r *Request) parseSetting(args []string) error {
	if r.Command == "get" && len(args) == 0 {
		return nil
	}
	if len(args) == 0 {
		return fmt.Errorf(i18n.Text().CLIInvalidArguments, r.Command)
	}
	r.Key = args[0]
	if r.Command == "set" {
		if r.Key == "arguments" {
			if len(args) < 2 || args[1] != "--" {
				return errors.New(i18n.Text().CLIMissingArgumentSeparator)
			}
			r.Config.Arguments = args[2:]
			return config.ValidateArguments(r.Config.Arguments)
		}
		if len(args) != 2 {
			return errors.New(i18n.Text().CLIMissingKeyValue)
		}
		if config.IsEnvKey(r.Key) {
			var err error
			r.Env, err = config.ParseEnv(r.Key, args[1])
			return err
		}
		r.Value = args[1]
		_, err := (config.Config{}).With(r.Key, &r.Value)
		return err
	}
	if r.Key == "env" && len(args) <= 2 {
		if len(args) == 2 {
			r.Env.Name = args[1]
			return config.ValidateEnvName(r.Env.Name)
		}
		return nil
	}
	if len(args) != 1 {
		return fmt.Errorf(i18n.Text().CLIInvalidArguments, r.Command)
	}
	if r.Key == "arguments" {
		return nil
	}
	if r.Command == "reset" {
		_, err := (config.Config{}).With(r.Key, nil)
		return err
	}
	_, err := (config.Config{}).Get(r.Key)
	return err
}
