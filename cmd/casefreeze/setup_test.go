package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
)

func settingUp(t *testing.T) (*fakerpc.World, []string, *keypair.Full) {
	issuer, one, two, reviewer := keypair.MustRandom(), keypair.MustRandom(), keypair.MustRandom(), keypair.MustRandom()
	world := fakerpc.New(t).Deployment(issuer.Address(), one.Address(), two.Address(), reviewer.Address())
	wasm := filepath.Join(t.TempDir(), "casefreeze.wasm")
	if err := os.WriteFile(wasm, []byte("\x00asm\x01"), 0o600); err != nil {
		t.Fatal(err)
	}
	keys(t, nil, nil, issuer)
	return world, []string{"setup", "--rpc", world.URL, "--asset", "FAIR", "--officers", one.Address() + "," + two.Address(),
		"--reviewer", reviewer.Address(), "--wasm", wasm,
		"--emergency-window", "72h", "--cooldown", "168h", "--notice", "24h", "--answer-time", "120h"}, issuer
}

func TestSetupShowsThenDoes(t *testing.T) {
	world, args, issuer := settingUp(t)
	code, out, errs := casefreeze(args...)
	says(t, code, out, errs, exitComplete, "to do:", "1. let the issuer", "5. hand the token over",
		"Nothing was changed", "72h0m0s", "Accounts that already trust", "can give the token back")
	if len(world.Sent) != 0 {
		t.Fatalf("%d sent without --yes", len(world.Sent))
	}
	code, out, errs = casefreeze(append(args, "--yes")...)
	says(t, code, out, errs, exitComplete, "done  hand the token over", "Set up. The rules contract is C")
	if len(world.Sent) != 5 || strings.Contains(out+errs, issuer.Seed()[:20]) {
		t.Errorf("%d sent\n%s", len(world.Sent), out)
	}
	code, out, errs = casefreeze(append(args, "--yes")...)
	says(t, code, out, errs, exitComplete, "already in place")
	if len(world.Sent) != 5 {
		t.Errorf("%d sent by the second run", len(world.Sent)-5)
	}
}

func TestSetupTakesSpacedAndReorderedOfficers(t *testing.T) {
	world, args, _ := settingUp(t)
	code, out, errs := casefreeze(append(args, "--yes")...)
	says(t, code, out, errs, exitComplete, "Set up.")
	one, two, _ := strings.Cut(args[6], ",")
	code, out, errs = casefreeze(append(args, "--officers", two+", "+one, "--yes")...)
	says(t, code, out, errs, exitComplete, "already in place")
	if len(world.Sent) != 5 {
		t.Errorf("%d sent", len(world.Sent))
	}
}

// A setup that looks finished is still read back before it is called finished.
func TestAFinishedSetupIsReadBack(t *testing.T) {
	world, args, _ := settingUp(t)
	code, out, errs := casefreeze(append(args, "--yes")...)
	says(t, code, out, errs, exitComplete, "Set up.")
	for _, constructor := range world.Rules {
		constructor[2] = constructor[0]
	}
	code, out, errs = casefreeze(args...)
	says(t, code, out, errs, exitFailed, "not set up as planned")
}

func TestSetupSaysHowToCarryOn(t *testing.T) {
	world, args, _ := settingUp(t)
	world.FinalStatus = "FAILED"
	code, out, errs := casefreeze(append(args, "--yes")...)
	says(t, code, out, errs, exitFailed, "could not let the issuer", "Run the same command again")
}

func TestSetupMistakes(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(t *testing.T, args []string) []string
		want   string
	}{
		"no key":     {func(t *testing.T, a []string) []string { keys(t, nil, nil, nil); return a }, issuerKey},
		"no file":    {func(t *testing.T, a []string) []string { return append(a, "--wasm", "no-such") }, "no-such"},
		"no time":    {func(t *testing.T, a []string) []string { return append(a, "--notice", "0s") }, "usage"},
		"one flag":   {func(t *testing.T, a []string) []string { return []string{"setup", "--asset", "FAIR"} }, "usage"},
		"bad time":   {func(t *testing.T, a []string) []string { return append(a, "--notice", "soon") }, "notice"},
		"spare word": {func(t *testing.T, a []string) []string { return append(a, "now") }, "usage"},
	} {
		t.Run(name, func(t *testing.T) {
			world, args, _ := settingUp(t)
			code, out, errs := casefreeze(tt.change(t, append(args, "--yes"))...)
			says(t, code, out, errs, exitFailed, tt.want)
			if len(world.Sent) != 0 {
				t.Error("something was sent")
			}
		})
	}
}

func TestSetupSaysWhetherTheReviewerHasASpareKey(t *testing.T) {
	world, args, _ := settingUp(t)
	reviewer := args[slices.Index(args, "--reviewer")+1]
	code, out, errs := casefreeze(args...)
	says(t, code, out, errs, exitComplete, "one key that can sign", "Add a spare key")

	world.Keys[reviewer] = fakerpc.AccountKeys{Own: 1, Others: map[string]uint32{keypair.MustRandom().Address(): 1}}
	code, out, errs = casefreeze(args...)
	says(t, code, out, errs, exitComplete, "Nothing was changed")
	if strings.Contains(out, "one key that can sign") {
		t.Errorf("warned although there is a spare:\n%s", out)
	}

	world.Keys[reviewer] = fakerpc.AccountKeys{Own: 1, Needs: 2}
	code, out, errs = casefreeze(args...)
	says(t, code, out, errs, exitComplete, "No single key")
}
