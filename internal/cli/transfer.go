package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
)

// Options can surround the operands. A lone dash is a stream, while
// "--" makes every subsequent argument literal, including dash-prefixed names.
func (r *Request) parseTransfer(cmd *commandHelp, args []string) error {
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
			return fmt.Errorf("%s 不接受选项值", flag)
		}
		if seen[opt.long] {
			return fmt.Errorf("重复指定选项 %s", opt.long)
		}
		seen[opt.long] = true
		switch opt.long {
		case helpOption.long:
			r.Help = true
			return nil
		case "--force":
			r.Force = true
		case "--replace":
			r.Replace = true
		case "--dry-run":
			r.DryRun = true
		case "--name":
			if !inline {
				if len(args) == 0 || strings.HasPrefix(args[0], "-") {
					return errors.New("请指定任务名，名称以 - 开头时使用 --name=名称")
				}
				value, args = args[0], args[1:]
			}
			if err := config.ValidateName(value); err != nil {
				return err
			}
			r.Name = value
		}
	}
	if r.Command == "export" {
		if len(operands) != 2 {
			return errors.New("请指定要导出的任务名和 XML 文件路径或 -")
		}
		r.Name, operands = operands[0], operands[1:]
		if err := config.ValidateName(r.Name); err != nil {
			return err
		}
	}
	if len(operands) != 1 || strings.TrimSpace(operands[0]) == "" {
		return errors.New("请指定一个 XML 文件路径或 -")
	}
	r.File = operands[0]
	return nil
}
