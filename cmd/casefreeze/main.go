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

const usage = `usage: casefreeze <command> --contract C... [--rpc URL]

watch    say which open cases need a person (needs no key)
freeze   --holder G... --reason FILE [--order FILE [--court]] [--another]
         open a case, then fully revoke if the issuer's key is given
revoke   --holder G...
         the second step alone, for a holder with an open case

An ordered freeze by two officers on two computers:
prepare  --officer G... --second G... --holder G... --reason FILE --order FILE [--court] --out FILE
         write the request; needs no key
approve  --request FILE --reason FILE --order FILE [--sign]
         second officer: check it against your own documents, then sign
submit   --request FILE [--another]
         first officer: send it

Keys are read from the environment:
  CASEFREEZE_OFFICER_KEY   freeze, submit
  CASEFREEZE_SECOND_KEY    approve --sign, and freeze with an order on one computer
  CASEFREEZE_ISSUER_KEY    revoke, and freeze or submit when you hold it

Testnet only.
  watch         exit 0 nothing needs attention, 1 something does, 2 it could not check
  freeze,submit exit 0 complete, 1 the case is open but not complete, 2 failed; the message says why

Not built yet: confirm, release, clawback, appeal, decide, status.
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
		"watch":   runWatch,
		"freeze":  runFreeze,
		"revoke":  runRevoke,
		"prepare": runPrepare,
		"approve": runApprove,
		"submit":  runSubmit,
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
