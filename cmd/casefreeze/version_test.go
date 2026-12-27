package main

import (
	"runtime"
	"testing"
)

func TestVersion(t *testing.T) {
	code, out, errs := casefreeze("version")
	says(t, code, out, errs, exitComplete, "casefreeze ", " "+runtime.GOOS+"/"+runtime.GOARCH+"\n")
	code, out, errs = casefreeze("version", "--contract")
	says(t, code, out, errs, exitFailed, "usage")
}
