package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/casefreeze/kit/casework"
	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/trustline"
)

// hold and release-held are for a stop the issuer made for a reason of its own, which closing a case
// would otherwise undo.

func runHold(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("hold", errs)
	holder := flags.String("holder", "", "the holder under a case whom the issuer has also stopped (G... or C...)")
	reasonFile := flags.String("reason", "", "the issuer's document saying why")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *holder == "" || *reasonFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	reason, err := fingerprintOf(*reasonFile)
	if err != nil {
		return fail(err)
	}
	issuer, err := needKey(issuerKey, "the issuer's")
	if err != nil {
		return fail(err)
	}
	config, err := client.Config(ctx)
	if err != nil {
		return fail(err)
	}
	if err := client.Writer(issuer).Hold(ctx, issuer.Address(), *holder, reason); err != nil {
		return unsure(errs, err)
	}
	fmt.Fprintf(out, "the hold is recorded\nreason  %x\n\n", reason)
	fmt.Fprintf(out, "When the holder's last case closes they stay stopped for %s. After that anyone can release\n"+
		"them with release-held. To stop them for longer, open a case.\n",
		time.Duration(config.EmergencyWindow)*time.Second)
	return exitComplete
}

func runReleaseHeld(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("release-held", errs)
	holder := flags.String("holder", "", "the holder whose hold is over (G... or C...)")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *holder == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	payer, err := needKey(holderKey, "the holder's, or any account's,")
	if err != nil {
		return fail(err)
	}
	state, err := casework.ReleaseHeld(ctx, client, client.Writer(payer), payer.Address(), *holder)
	switch {
	case errors.Is(err, chain.ErrUnconfirmed):
		return unsure(errs, err)
	case errors.Is(err, casework.ErrUnread):
		fmt.Fprintf(errs, "casefreeze: %v\n", err)
		return exitIncomplete
	case err != nil:
		return fail(err)
	}
	fmt.Fprintln(out, "the hold is over")
	switch state {
	case trustline.Authorized:
		fmt.Fprintln(out, "the holder can send again")
	case trustline.Missing:
		fmt.Fprintln(out, "the holder has no trustline any more, so there was nothing to unfreeze")
	default:
		fmt.Fprintln(out, "NOT unfrozen: the holder still cannot send")
		return exitIncomplete
	}
	return exitComplete
}

// heldStanding says how a holder stands once their last case has closed under the issuer's hold.
func heldStanding(out io.Writer, rules, holder string, after casework.After) int {
	switch after.State {
	case trustline.Authorized:
		fmt.Fprintln(out, "NOT stopped: the issuer has a hold on the holder, but the account is authorized, so the holder can send")
	case trustline.Missing:
		fmt.Fprintln(out, "NOT stopped: the holder has no trustline. A hold cannot stop a new one; if they add it again, open a case")
	case trustline.Limited:
		fmt.Fprintln(out, "NOT complete: the holder cannot send, but any offers they made earlier can still be taken, and tokens\n"+
			"they put in a liquidity pool can still be bought. To finish, open a case and revoke.")
	default:
		fmt.Fprintf(out, "the holder stays stopped: the issuer has a hold until %s\nAfter that anyone can release them:\n"+
			"  casefreeze release-held --contract %s --holder %s\n", casework.Date(after.Held.Until), rules, holder)
		return exitComplete
	}
	return exitIncomplete
}
