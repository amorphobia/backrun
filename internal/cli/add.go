package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
	"github.com/amorphobia/backrun/internal/i18n"
)

// The two operands stay ordered even when options appear between them.
// After both operands, "--" ends parsing and the target owns the rest.
func (r *Request) parseAdd(cmd *commandHelp, args []string) error {
	var operands, params []string
	var environment []config.EnvVar
	values := make(map[string]string)
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if arg == "--" {
			if len(operands) == 2 {
				params = args
				break
			}
			// Preserve the existing "add -- -name path" escape.
			if len(operands) != 0 || len(args) == 0 {
				return errors.New(i18n.Text().CLIAddOperandsBeforeSeparator)
			}
			operands = append(operands, args[0])
			args = args[1:]
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			if len(operands) == 2 {
				return errors.New(i18n.Text().CLIAddArgumentsAfterSeparator)
			}
			operands = append(operands, arg)
			continue
		}

		name, value, inline := strings.Cut(arg, "=")
		opt, err := cmd.findOption(name)
		if err != nil {
			return err
		}
		if opt == helpOption {
			if inline {
				return fmt.Errorf(i18n.Text().CLIFlagTakesNoValue, name)
			}
			r.Help = true
			return nil
		}
		if !inline {
			if opt.metavar == "" {
				value = "true"
			} else {
				if len(args) == 0 || strings.HasPrefix(args[0], "-") {
					return fmt.Errorf(i18n.Text().CLIFlagNeedsValue, name, opt.metavar, name)
				}
				value, args = args[0], args[1:]
			}
		}
		key := strings.TrimPrefix(opt.long, "--")
		if config.IsEnvKey(key) {
			v, err := config.ParseEnv(key, value)
			if err != nil {
				return err
			}
			// Keep every rule until validation so conflicting names cannot
			// silently replace one another, even across different options.
			environment = append(environment, v)
			continue
		}
		if _, exists := values[opt.long]; exists {
			return fmt.Errorf(i18n.Text().CLIDuplicateOption, opt.long)
		}
		values[opt.long] = value
	}
	if len(operands) != 2 {
		return errors.New(i18n.Text().CLIAddMissingOperands)
	}
	r.Name = operands[0]
	if err := config.ValidateName(r.Name); err != nil {
		return err
	}
	c, err := config.New(operands[1], params)
	if err != nil {
		return err
	}
	// Long option names match set keys. Apply in a stable order and finish
	// validation before the CLI opens Task Scheduler.
	for _, opt := range cmd.options {
		if value, ok := values[opt.long]; ok {
			c, err = c.With(strings.TrimPrefix(opt.long, "--"), &value)
			if err != nil {
				return err
			}
		}
	}
	c.Environment = environment
	if err := c.Validate(); err != nil {
		return err
	}
	r.Config = c
	return nil
}
