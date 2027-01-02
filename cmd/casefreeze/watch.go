package main

import (
	"context"
	"fmt"
	"io"

	"github.com/casefreeze/kit/casework"
	"github.com/casefreeze/kit/watch"
)

var meaning = map[watch.Warning]string{
	watch.Bypassed:      "The case is open, but the holder's trustline is authorized, so the holder can send.\n      If the case still stands, an officer can apply it again with the contract's refreeze,\n      which the kit has no command for: its README shows the call.",
	watch.NoTrustline:   "The case is open, but the holder has deleted the trustline. If they add it again, the new one\n      may not be frozen.",
	watch.Incomplete:    "The holder cannot send, but any offers they made earlier can still be taken, and tokens they\n      put in a liquidity pool can still be bought. The issuer's key has to send a full revoke (casefreeze revoke).",
	watch.Expired:       "No order arrived in time. The holder stays frozen until someone releases them, which anyone\n      can do (casefreeze release-late).",
	watch.AppealWaiting: "The holder appealed and the reviewer has not answered.",
	watch.AnswerOverdue: "The reviewer did not answer in time. Anyone can now release the holder\n      (casefreeze release-late).",
}

func runWatch(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("watch", errs)
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	report, err := watch.Scan(ctx, client)
	if err != nil {
		fmt.Fprintf(errs, "casefreeze: could not check: %v\n", err)
		return exitFailed
	}
	write(out, report)
	if len(report.Findings)+len(report.HoldsOver) > 0 {
		return exitAttention
	}
	return exitQuiet
}

func write(out io.Writer, report watch.Report) {
	fmt.Fprintf(out, "cases: %d, open: %d, needing attention: %d\n", report.Cases, report.Open,
		len(report.Findings)+len(report.HoldsOver))
	for _, finding := range report.Findings {
		fmt.Fprintf(out, "\ncase %d  holder %s\n", finding.ID, finding.Case.Holder)
		for _, warning := range finding.Warnings {
			fmt.Fprintf(out, "  %s\n      %s\n", warning, meaning[warning])
		}
	}
	for _, hold := range report.HoldsOver {
		fmt.Fprintf(out, "\nholder %s\n  hold over\n      The issuer's hold ended on %s, and the holder stays stopped until somebody\n"+
			"      lifts it, which anyone can do (casefreeze release-held).\n", hold.Holder, casework.Date(hold.Until))
	}
}
