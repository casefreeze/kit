// Command casefreeze is the issuer's and holder's command line. No command works yet.
package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `usage: casefreeze <command>

Planned commands (none is built yet):
  freeze    confirm    release    clawback
  appeal    decide     status     watch
`

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(args []string, errs io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintf(errs, "casefreeze: %q is not built yet\n\n", args[0])
	}
	fmt.Fprint(errs, usage)
	return 2
}
