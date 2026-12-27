package main

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
)

// runVersion says which release this is. Go records it from the tag the program was built from.
func runVersion(_ context.Context, args []string, out, errs io.Writer) int {
	if len(args) > 0 {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	version := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		version = info.Main.Version
	}
	fmt.Fprintf(out, "casefreeze %s %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
	return exitComplete
}
