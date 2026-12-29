package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/amorphobia/backrun/internal/config"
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
				return errors.New("--stdout 和 --stderr 不能同时使用")
			}
			r.Stream = strings.TrimPrefix(opt.long, "--")
		case "--limit":
			if !inline && len(args) > 0 {
				value, args = args[0], args[1:]
			}
			n, err := strconv.ParseUint(value, 10, strconv.IntSize-1)
			if err != nil {
				return errors.New("--limit 需要非负整数，0 表示全部记录")
			}
			r.Limit = int(n)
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
	switch r.Command {
	case "list":
		if len(operands) != 0 {
			return errors.New("list 不接受任务名")
		}
		return nil
	case "info", "status", "check", "repair", "events", "log", "stop", "restart":
		if r.All {
			if len(operands) != 0 {
				return errors.New("--all 不能与任务名同时使用")
			}
			return nil
		}
		if len(operands) == 0 {
			if r.Command == "check" {
				return errors.New("check 需要指定任务名或 --all")
			}
			if r.Command != "repair" && r.Command != "events" {
				return fmt.Errorf("%s 需要一个任务名", r.Command)
			}
			if r.Rebind {
				return errors.New("--rebind 必须指定一个已停止的任务")
			}
			return nil
		}
		if len(operands) > 1 {
			return fmt.Errorf("%s 最多接受一个任务名", r.Command)
		}
		if r.System {
			return errors.New("--system 不能与任务名同时使用")
		}
		r.Name = operands[0]
		return config.ValidateName(r.Name)
	case "copy", "rename":
		if len(operands) != 2 {
			return fmt.Errorf("%s 需要原任务名和新任务名", r.Command)
		}
		r.Name, r.NewName = operands[0], operands[1]
		return config.ValidateNewName(r.Name, r.NewName)
	case "export":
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
