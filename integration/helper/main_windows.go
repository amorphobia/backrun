// A short-lived test target. The starter exits immediately after launching an
// optional successor. Each observation is published by an atomic rename.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

type observation struct {
	PID, Parent int
	Millis      int64
	Directory   string
	Arguments   []string
	Input       []byte
	Environment map[string]bool `json:",omitempty"`
}

// T15 records comparisons only. Never serialize the inherited environment.
func checkEnvironment() map[string]bool {
	literal, hasLiteral := os.LookupEnv("BACKRUN_T15_LITERAL")
	empty, hasEmpty := os.LookupEnv("BACKRUN_T15_EMPTY")
	expanded, hasExpanded := os.LookupEnv("BACKRUN_T15_EXPANDED")
	_, hasPathExt := os.LookupEnv("PATHEXT")
	root := os.Getenv("SystemRoot")
	return map[string]bool{
		"Literal":  literal == "LiteralT15=中文 & <tag> %SystemRoot%",
		"Empty":    hasEmpty && empty == "",
		"Expanded": root != "" && expanded == "ExpandT15="+root+";%BACKRUN_T15_LITERAL%",
		"PathExt":  hasPathExt,
		"Cleared":  !hasLiteral && !hasEmpty && !hasExpanded,
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(91)
	}
}

func record(kind string, input []byte) {
	dir, err := os.Getwd()
	check(err)
	o := observation{
		PID: os.Getpid(), Parent: os.Getppid(), Millis: time.Now().UnixMilli(),
		Directory: dir, Arguments: os.Args[4:], Input: input,
	}
	if len(o.Arguments) > 0 && o.Arguments[0] == "--probe-env" {
		o.Environment = checkEnvironment()
	}
	data, err := json.Marshal(o)
	check(err)
	name := fmt.Sprintf("%s.%s-%d.json", os.Args[1], kind, os.Getpid())
	check(os.WriteFile(name+".tmp", data, 0600))
	check(os.Rename(name+".tmp", name))
}

func main() {
	if len(os.Args) < 4 {
		os.Exit(90)
	}
	hold, err := time.ParseDuration(os.Args[3])
	check(err)
	if os.Args[2] == "child" {
		record("child", nil)
		time.Sleep(hold)
		record("done", nil)
		return
	}
	code, err := strconv.Atoi(os.Args[2])
	check(err)
	input, err := io.ReadAll(os.Stdin)
	check(err)
	record("start", input)
	// Include non-UTF-8 bytes to catch text conversions and missing flushes.
	_, err = os.Stdout.Write([]byte{0xff, 'O', 0, '\n'})
	check(err)
	_, err = os.Stderr.Write([]byte{0xfe, 'E', 0, '\n'})
	check(err)
	if hold > 0 {
		self, err := os.Executable()
		check(err)
		cmd := exec.Command(self, os.Args[1], "child", os.Args[3])
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		check(cmd.Start())
	}
	os.Exit(code)
}
