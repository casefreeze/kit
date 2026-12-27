// Command casefreeze is the issuer's and holder's command line.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/casefreeze/kit/chain"
)

const usage = `usage: casefreeze <command> [--rpc URL]

setup    --asset CODE --officers G...,G... --reviewer G... --wasm FILE
         --emergency-window 72h --cooldown 168h --notice 24h --answer-time 120h [--yes]
         put a new deployment in place; without --yes, only show what would be done

version  say which release this is

Every command below also takes --contract C...

For a holder:
status   --holder G... [--asset CODE:ISSUER instead of --contract]
         say whether they are frozen, under which case, and what they can do (needs no key)
appeal   --case N --appeal FILE
         ask the reviewer to look at the case, once
release-late --case N --holder G...
         lift a freeze whose time ran out: no order came, or no answer to the appeal

For the issuer, its officers and the reviewer:
watch    say which open cases need a person (needs no key)
freeze   --holder G... --reason FILE [--order FILE [--court]] [--another]
         open a case, then fully revoke if the issuer's key is given; a second case on a holder
         needs --another, and one of the two must be from a court
revoke   --holder G...
         the second step alone, for a holder with an open case
confirm  --case N --holder G... --reason FILE --order FILE [--court]
         a second officer attaches an order, so the freeze no longer runs out
release  --case N --holder G...
         two officers close a case, on one computer
clawback --case N --holder G... --amount N [--another] [--yes]
         two officers take tokens back under an ordered case; without --yes, only show
decide   --case N --holder G... --decision FILE (--uphold | --reject)
         the reviewer answers an appeal

Two officers on two computers, for an ordered freeze, a release or a clawback:
prepare          --officer G... --second G... --holder G... --reason FILE --order FILE [--court] --out FILE
prepare-release  --officer G... --second G... --case N --holder G... --out FILE
prepare-clawback --officer G... --second G... --case N --holder G... --amount N [--another] --out FILE
                 first officer: write the request; needs no key
approve          --request FILE (--reason FILE --order FILE | --holder G... [--amount N]) [--sign]
                 second officer: check it against what you know, then sign
submit           --request FILE [--another]
                 first officer: send it

Changing the officers, which the reviewer and everyone who joins must also sign:
prepare-officers --officer G... --second G... --officers G...,G... --out FILE
                 first officer: write the change; needs no key
approve-officers --request FILE --officers G...,G... [--sign]
                 second officer, reviewer and each new officer, in turn: check, then sign
submit-officers  --request FILE
                 first officer: send it

Keys are read from the environment:
  CASEFREEZE_OFFICER_KEY   freeze, confirm, release, clawback, submit
  CASEFREEZE_SECOND_KEY    approve --sign, and freeze with an order, release or clawback on one computer
  CASEFREEZE_REVIEWER_KEY  decide; the reviewer's own key, or a spare one on their account
  CASEFREEZE_ISSUER_KEY    setup, revoke, and freeze or submit when you hold it
  CASEFREEZE_HOLDER_KEY    appeal; and release-late, where any account's key will do
approve-officers --sign takes the one of the first three keys that is yours, and only one.

Testnet only.
  watch  exit 0 nothing needs attention, 1 something does, 2 it could not check
  status exit 0 no case is open and the holder can send, 1 anything else, 2 it could not check
  others exit 0 done, 1 done but something is left to do, 2 failed; the message says why
`

const (
	exitQuiet     = 0
	exitAttention = 1
	exitFailed    = 2
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, out, errs io.Writer) int {
	commands := map[string]func(context.Context, []string, io.Writer, io.Writer) int{
		"version": runVersion,
		"setup":   runSetup,
		"watch":   runWatch,
		"freeze":  runFreeze,
		"revoke":  runRevoke,
		"prepare": runPrepare,
		"approve": runApprove,
		"submit":  runSubmit,
		"confirm": runConfirm,
		"release": runRelease,
		"decide":  runDecide,
		"status":  runStatus,
		"appeal":  runAppeal,

		"release-late":     runReleaseLate,
		"clawback":         runClawback,
		"prepare-release":  runPrepareRelease,
		"prepare-clawback": runPrepareClawback,
		"prepare-officers": runPrepareOfficers,
		"approve-officers": runApproveOfficers,
		"submit-officers":  runSubmitOfficers,
	}
	if len(args) == 0 {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	command, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(errs, "casefreeze: %q is not built\n\n%s", args[0], usage)
		return exitFailed
	}
	return command(ctx, args[1:], out, errs)
}

// target is the contract a command works on.
type target struct{ rules, rpcURL string }

func newFlags(name string, errs io.Writer) (*flag.FlagSet, *target) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(errs)
	flags.Usage = func() { fmt.Fprint(errs, usage) }
	t := &target{}
	flags.StringVar(&t.rules, "contract", "", "address of the rules contract (C...)")
	flags.StringVar(&t.rpcURL, "rpc", chain.TestnetRPC, "Stellar RPC server")
	return flags, t
}

// client parses the arguments and returns a client for the contract they name.
func (t *target) client(flags *flag.FlagSet, args []string, errs io.Writer) (*chain.Client, bool) {
	if err := flags.Parse(args); err != nil {
		return nil, false
	}
	if t.rules == "" || flags.NArg() > 0 {
		fmt.Fprint(errs, usage)
		return nil, false
	}
	client, err := chain.New(t.rpcURL, t.rules)
	if err != nil {
		fmt.Fprintf(errs, "casefreeze: %v\n", err)
		return nil, false
	}
	return client, true
}
