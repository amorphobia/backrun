package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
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
				return errors.New("请在目标参数分隔符 -- 前指定任务名和程序路径")
			}
			operands = append(operands, args[0])
			args = args[1:]
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			if len(operands) == 2 {
				return errors.New("目标程序的参数必须放在 -- 之后")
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
				return fmt.Errorf("%s 不接受选项值", name)
			}
			r.Help = true
			return nil
		}
		if !inline {
			if opt.metavar == "" {
				value = "true"
			} else {
				if len(args) == 0 || strings.HasPrefix(args[0], "-") {
					return fmt.Errorf("%s 需要 %s，值以 - 开头时请使用 %s=值", name, opt.metavar, name)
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
			return fmt.Errorf("重复指定选项 %s", opt.long)
		}
		values[opt.long] = value
	}
	if len(operands) != 2 {
		return errors.New("请指定任务名和程序路径")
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
