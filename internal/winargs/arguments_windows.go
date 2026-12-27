// Package winargs handles the argument portion of a Windows command line.
package winargs

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows"
)

// Format and Parse deal only with arguments. The executable is a separate
// field and Windows applies different quoting rules to that first token.
func Format(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = windows.EscapeArg(arg)
	}
	return strings.Join(quoted, " ")
}

func Parse(line string) ([]string, error) {
	if strings.ContainsAny(line, "\r\n") {
		return nil, errors.New("参数含有换行，请使用逐项编辑或多行导入")
	}
	// CommandLineToArgvW accepts an unfinished quotation. Don't let an
	// unmatched quote silently absorb the remaining arguments during editing.
	quoted, escaped := false, false
	for _, r := range line {
		if r == '"' && !escaped {
			quoted = !quoted
		}
		escaped = r == '\\' && !escaped
	}
	if quoted {
		return nil, errors.New("启动参数中的双引号尚未闭合")
	}
	argv, err := windows.DecomposeCommandLine("app.exe " + line)
	if err != nil {
		return nil, errors.New("启动参数无法解析，请检查是否包含空字符")
	}
	return argv[1:], nil
}
