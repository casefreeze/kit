// Command casefreeze is the issuer's and holder's command line. Only watch is built.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/watch"
)

const usage = `usage: casefreeze watch --contract C... [--rpc URL]

watch reads every case on testnet and says which open ones need a person.
It only reads, so it needs no key.
  exit 0  nothing needs attention
  exit 1  something does
  exit 2  it could not check

Planned commands (none is built yet):
  freeze    confirm    release    clawback    appeal    decide    status
`

const (
	exitQuiet     = 0
	exitAttention = 1
	exitFailed    = 2
)

var meaning = map[watch.Warning]string{
	watch.Bypassed:      "The holder can send although the case is open, so someone went around the contract.\n      If the case still stands, an officer can apply it again with refreeze.",
	watch.Incomplete:    "The holder cannot send, but any offers they made earlier can still be taken.\n      The issuer's key has to send a full revoke.",
	watch.Expired:       "No order arrived in time. The holder stays frozen until someone calls release_expired.",
	watch.AppealWaiting: "The holder appealed and the reviewer has not answered.",
}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, out, errs io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	if args[0] != "watch" {
		fmt.Fprintf(errs, "casefreeze: %q is not built\n\n%s", args[0], usage)
		return exitFailed
	}

	flags := flag.NewFlagSet("watch", flag.ContinueOnError)
	flags.SetOutput(errs)
	flags.Usage = func() { fmt.Fprint(errs, usage) }
	rules := flags.String("contract", "", "address of the rules contract (C...)")
	rpcURL := flags.String("rpc", chain.TestnetRPC, "Stellar RPC server")
	if err := flags.Parse(args[1:]); err != nil {
		return exitFailed
	}
	if *rules == "" || flags.NArg() > 0 {
		fmt.Fprint(errs, usage)
		return exitFailed
	}

	client, err := chain.New(*rpcURL, *rules)
	if err != nil {
		fmt.Fprintf(errs, "casefreeze: %v\n", err)
		return exitFailed
	}
	report, err := watch.Scan(ctx, client)
	if err != nil {
		fmt.Fprintf(errs, "casefreeze: could not check: %v\n", err)
		return exitFailed
	}
	write(out, report)
	if len(report.Findings) > 0 {
		return exitAttention
	}
	return exitQuiet
}

func write(out io.Writer, report watch.Report) {
	fmt.Fprintf(out, "cases: %d, open: %d, needing attention: %d\n", report.Cases, report.Open, len(report.Findings))
	for _, finding := range report.Findings {
		fmt.Fprintf(out, "\ncase %d  holder %s\n", finding.ID, finding.Case.Holder)
		for _, warning := range finding.Warnings {
			fmt.Fprintf(out, "  %s\n      %s\n", warning, meaning[warning])
		}
	}
}
