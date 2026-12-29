package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
)

// Options can surround the operands. A lone dash is an operand (a stream for
// XML transfers). After "--", even dash-prefixed names are literal.
func (r *Request) parseMixed(cmd *commandHelp, args []string) error {
	var operands []string
	seen := make(map[string]bool)
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if arg == "--" {
			operands = append(operands, args...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			operands = append(operands, arg)
			continue
		}
		flag, value, inline := strings.Cut(arg, "=")
		opt, err := cmd.findOption(flag)
		if err != nil {
			return err
		}
		if inline && opt.metavar == "" {
			return fmt.Errorf(i18n.Text().CLIFlagTakesNoValue, flag)
		}
		if seen[opt.long] {
			return fmt.Errorf(i18n.Text().CLIDuplicateOption, opt.long)
		}
		seen[opt.long] = true
		switch opt.long {
		case helpOption.long:
			r.Help = true
			return nil
		case autostartOption.long:
			r.Config.Autostart = true
		case "--force":
			r.Force = true
		case "--replace":
			r.Replace = true
		case "--dry-run":
			r.DryRun = true
		case "--rebind":
			r.Rebind = true
		case jsonOption.long:
			r.JSON = true
		case "--all":
			r.All = true
		case "--system":
			r.System = true
		case "--reverse":
			r.Reverse = true
		case "--gui":
			r.GUI = true
		case "--stdout", "--stderr":
			if r.Stream != "" {
				return errors.New(i18n.Text().CLIConflictingStreams)
			}
			r.Stream = strings.TrimPrefix(opt.long, "--")
		case "--limit":
			if !inline && len(args) > 0 {
				value, args = args[0], args[1:]
			}
			n, err := strconv.ParseUint(value, 10, strconv.IntSize-1)
			if err != nil {
				return errors.New(i18n.Text().CLIInvalidLimit)
			}
			r.Limit = int(n)
		case "--name":
			if !inline {
				if len(args) == 0 || strings.HasPrefix(args[0], "-") {
					return errors.New(i18n.Text().CLIMissingNameOption)
				}
				value, args = args[0], args[1:]
			}
			if err := config.ValidateName(value); err != nil {
				return err
			}
			r.Name = value
		}
	}
	switch r.Command {
	case "list":
		if len(operands) != 0 {
			return errors.New(i18n.Text().CLIListUnexpectedName)
		}
		return nil
	case "info", "status", "check", "repair", "events", "log", "stop", "restart":
		if r.All {
			if len(operands) != 0 {
				return errors.New(i18n.Text().CLIAllUnexpectedName)
			}
			return nil
		}
		if len(operands) == 0 {
			if r.Command == "check" {
				return errors.New(i18n.Text().CLICheckMissingName)
			}
			if r.Command != "repair" && r.Command != "events" {
				return fmt.Errorf(i18n.Text().CLICommandMissingName, r.Command)
			}
			if r.Rebind {
				return errors.New(i18n.Text().CLIRebindMissingTask)
			}
			return nil
		}
		if len(operands) > 1 {
			return fmt.Errorf(i18n.Text().CLITooManyNames, r.Command)
		}
		if r.System {
			return errors.New(i18n.Text().CLISystemUnexpectedName)
		}
		r.Name = operands[0]
		return config.ValidateName(r.Name)
	case "copy", "rename":
		if len(operands) != 2 {
			return fmt.Errorf(i18n.Text().CLIMissingNamePair, r.Command)
		}
		r.Name, r.NewName = operands[0], operands[1]
		return config.ValidateNewName(r.Name, r.NewName)
	case "export":
		if len(operands) != 2 {
			return errors.New(i18n.Text().CLIMissingExportOperands)
		}
		r.Name, operands = operands[0], operands[1:]
		if err := config.ValidateName(r.Name); err != nil {
			return err
		}
	}
	if len(operands) != 1 || strings.TrimSpace(operands[0]) == "" {
		return errors.New(i18n.Text().CLIMissingXMLPath)
	}
	r.File = operands[0]
	return nil
}
