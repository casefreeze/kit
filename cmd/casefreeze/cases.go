package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/casefreeze/kit/casework"
	"github.com/casefreeze/kit/trustline"
	"github.com/stellar/go-stellar-sdk/strkey"
)

// confirm, release and decide act on a case that is already open.

// caseFlags adds the two flags that say which case, and about whom.
func caseFlags(flags *flag.FlagSet) *casework.Target {
	target := &casework.Target{}
	flags.Uint64Var(&target.Case, "case", 0, "case number")
	flags.StringVar(&target.Holder, "holder", "", "the holder the case is about (G... or C...)")
	return target
}

func named(target *casework.Target) bool { return target.Case != 0 && target.Holder != "" }

// standing says how the holder is left, and exits 1 when something is still to be done.
// stoppedElsewhere is printed when closing the last case authorized the account. The contract cannot tell a stop the
// issuer made for a reason of its own from the one that finished the freeze, so both are undone.
const stoppedElsewhere = "If the issuer had also stopped this account for another reason, the issuer has to stop it again:\n" +
	"closing the case authorized it."

func standing(out, errs io.Writer, rules string, target casework.Target, after casework.After, err error) int {
	if errors.Is(err, casework.ErrUnread) {
		fmt.Fprintf(errs, "casefreeze: %v\n", err)
		return exitIncomplete
	}
	if err != nil {
		return failure(errs)(err)
	}
	if after.Closed {
		fmt.Fprintf(out, "case %d is closed\n", target.Case)
	} else {
		fmt.Fprintf(out, "case %d is open\n", target.Case)
	}
	if after.Closed && after.Open == 0 && after.Held != nil {
		return heldStanding(out, rules, target.Holder, after)
	}
	// Whether any case is still open, this one or another.
	held := !after.Closed || after.Open > 0
	switch {
	case after.State == trustline.Missing && held:
		fmt.Fprintln(out, "NOT complete: the holder has deleted the trustline. If they add it again, the new one may not be frozen")
		return exitIncomplete
	case after.State == trustline.Revoked && after.Deletable && held:
		fmt.Fprintf(out, "NOT complete: the trustline is empty, so the holder can delete it, and the freeze with it.\n"+
			"Finish with the issuer's key in %s:\n  casefreeze revoke --contract %s --holder %s\n",
			issuerKey, rules, target.Holder)
		return exitIncomplete
	case held && after.State == trustline.Authorized:
		fmt.Fprintln(out, "NOT frozen: a case is open, but the holder is authorized, so the holder can send")
		return exitIncomplete
	case held && after.State == trustline.Limited:
		fmt.Fprintf(out, "NOT complete: any offers the holder made earlier can still be taken, and tokens they\nput in a liquidity pool can still be bought.\n"+
			"Finish with the issuer's key in %s:\n  casefreeze revoke --contract %s --holder %s\n",
			issuerKey, rules, target.Holder)
		return exitIncomplete
	case after.Closed && after.Open > 0:
		fmt.Fprintf(out, "the holder stays frozen: %d other open case(s)\n", after.Open)
	case after.Closed && after.State == trustline.Authorized && strkey.IsValidContractAddress(target.Holder):
		fmt.Fprintln(out, "the contract can send and receive again")
		fmt.Fprintln(out, stoppedElsewhere)
	case after.Closed && after.State == trustline.Authorized:
		fmt.Fprintln(out, "the holder can send again; offers removed by the freeze do not come back")
		fmt.Fprintln(out, stoppedElsewhere)
	case after.Closed && after.State == trustline.Missing:
		fmt.Fprintln(out, "the holder has no trustline any more, so there was nothing to unfreeze")
	case after.Closed:
		fmt.Fprintln(out, "NOT unfrozen: no case is open and the holder still cannot send")
		return exitIncomplete
	default:
		fmt.Fprintln(out, "the holder stays frozen")
	}
	return exitComplete
}

func runConfirm(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("confirm", errs)
	about := caseFlags(flags)
	reasonFile := flags.String("reason", "", "your copy of the document saying why")
	orderFile := flags.String("order", "", "order document")
	court := flags.Bool("court", false, "the order is from a court or agency")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if !named(about) || *reasonFile == "" || *orderFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	reason, err := fingerprintOf(*reasonFile)
	if err != nil {
		return fail(err)
	}
	order, err := fingerprintOf(*orderFile)
	if err != nil {
		return fail(err)
	}
	officer, err := needKey(officerKey, "the second officer's")
	if err != nil {
		return fail(err)
	}
	after, err := casework.Confirm(ctx, client, client.Writer(officer), officer.Address(), *about, reason, order, *court)
	if err == nil {
		fmt.Fprintf(out, "the order is recorded, and the freeze no longer runs out\norder   %x\n", order)
	}
	return standing(out, errs, target.rules, *about, after, err)
}

func runRelease(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("release", errs)
	about := caseFlags(flags)
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if !named(about) {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	officer, err := needKey(officerKey, "the first officer's")
	if err != nil {
		return fail(err)
	}
	second, err := needKey(secondKey, "the second officer's")
	if err != nil {
		return fail(err)
	}
	after, err := casework.Release(ctx, client, client.Writer(officer, second), officer.Address(), second.Address(), *about)
	return standing(out, errs, target.rules, *about, after, err)
}

func runDecide(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("decide", errs)
	about := caseFlags(flags)
	decisionFile := flags.String("decision", "", "document giving the answer and why")
	uphold := flags.Bool("uphold", false, "the freeze was right")
	reject := flags.Bool("reject", false, "the freeze was wrong")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	// Exactly one of the two, so that leaving a flag out never decides an appeal.
	if !named(about) || *decisionFile == "" || *uphold == *reject {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	decision, err := fingerprintOf(*decisionFile)
	if err != nil {
		return fail(err)
	}
	reviewer, err := needKey(reviewerKey, "the reviewer's")
	if err != nil {
		return fail(err)
	}
	after, err := casework.Decide(ctx, client, client.Writer(reviewer), *about, *uphold, decision)
	if err == nil {
		fmt.Fprintf(out, "the answer is recorded\ndecision %x\n", decision)
		if *reject && !after.Closed {
			fmt.Fprintln(out, "the order is from a court, so it stands until two officers release it")
		}
	}
	return standing(out, errs, target.rules, *about, after, err)
}
