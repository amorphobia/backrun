package main

//go:generate windres -F pe-x86-64 -O coff -i assets/backrun.rc -o backrun_windows_amd64.syso

import (
	"fmt"
	"os"

	"github.com/amorphobia/backrun/internal/cli"
	"github.com/amorphobia/backrun/internal/console"
	"github.com/amorphobia/backrun/internal/core"
	"github.com/amorphobia/backrun/internal/desktop"
)

func main() {
	os.Exit(entry(os.Args[1:]))
}

func entry(args []string) int {
	if len(args) == 0 {
		console.DetachLegacy()
		if err := desktop.Show(); err != nil {
			return 1
		}
		return 0
	}
	r, err := cli.Parse(args)
	if err == nil && r.Command == "run" && !r.Help {
		console.DetachLegacy()
		return int(core.Run(r.Name))
	}
	console.Attach()
	if err != nil {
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
	if err := cli.Execute(r, os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "Backrun:", err)
		return 1
	}
	return 0
}
