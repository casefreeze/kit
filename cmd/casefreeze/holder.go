package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/casefreeze/kit/casework"
	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
	"github.com/stellar/go-stellar-sdk/strkey"
)

// status, appeal and release-late are for the holder.

func runStatus(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("status", errs)
	holder := flags.String("holder", "", "the account or contract to look up (G... or C...)")
	asset := flags.String("asset", "", "the token as CODE:ISSUER, when you do not know the contract")
	if err := flags.Parse(args); err != nil {
		return exitFailed
	}
	if *holder == "" || (target.rules == "") == (*asset == "") || flags.NArg() > 0 {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	// Reading failed, which must never look like "not frozen".
	fail := func(err error) int {
		fmt.Fprintf(errs, "casefreeze: could not check: %v\n", err)
		return exitFailed
	}
	if *asset != "" {
		rules, err := chain.FindRules(ctx, target.rpcURL, *asset)
		if err != nil {
			return fail(err)
		}
		target.rules = rules
	}
	client, err := chain.New(target.rpcURL, target.rules)
	if err != nil {
		return fail(err)
	}
	code, err := client.TokenCode(ctx)
	if err != nil {
		return fail(err)
	}
	stand, err := casework.Stand(ctx, client, *holder)
	if err != nil {
		return fail(err)
	}

	fmt.Fprintf(out, "holder    %s\ntoken     %s\ncontract  %s\n\n%s\n", *holder, code, target.rules, inWords(stand))
	for _, open := range stand.Open {
		showCase(out, target.rules, *holder, open, stand)
	}
	showHold(out, target.rules, *holder, stand)
	if stand.State == trustline.Authorized && len(stand.Open) == 0 {
		return exitQuiet
	}
	return exitAttention
}

// inWords says what the holder can do with the token right now.
func inWords(s casework.Standing) string {
	open := len(s.Open) > 0
	switch {
	case s.State == trustline.Authorized && !open:
		return "Not frozen: no case is open and the holder can send."
	case s.State == trustline.Authorized:
		return "NOT frozen, although a case is open: the holder's trustline is authorized, so the holder can send."
	case !open && s.Held != nil && s.State != trustline.Missing && s.State != trustline.Authorized:
		return "FROZEN: no case is open, but the issuer has a hold on this account."
	case s.State == trustline.Missing && !open:
		return "The holder has no trustline for this token, and no case is open."
	case s.State == trustline.Missing:
		return "A case is open, and the holder has no trustline for this token any more."
	case !open:
		return "The holder cannot use this token, and no case says why. The issuer did this itself, or has not\n" +
			"approved the holder yet. Ask the issuer: there is no case to appeal."
	case s.State == trustline.Limited:
		return "FROZEN: the holder can neither send nor receive this token. Offers they made earlier can still be taken, and tokens they put in a liquidity pool can still be bought."
	default:
		return "FROZEN: the holder can neither send nor receive this token."
	}
}

// showHold says what the issuer's hold on a holder means for them.
func showHold(out io.Writer, rules, holder string, s casework.Standing) {
	if s.Held == nil {
		return
	}
	fmt.Fprintf(out, "\nthe issuer has a hold on this account\n  reason    %x\n", s.Held.Reason)
	switch {
	case len(s.Open) > 0:
		fmt.Fprintf(out, "  After the last case closes the account stays stopped for %s.\n",
			time.Duration(s.Config.EmergencyWindow)*time.Second)
	case s.Held.Over(s.Now):
		fmt.Fprintf(out, "  The hold is over, so anyone can release the holder now:\n    casefreeze release-held --contract %s --holder %s\n", rules, holder)
	default:
		fmt.Fprintf(out, "  It runs until %s. After that anyone can release the holder.\n", casework.Date(s.Held.Until))
	}
}

// showCase says why a case is open, what comes next and what the holder can do about it.
func showCase(out io.Writer, rules, holder string, open casework.Numbered, s casework.Standing) {
	c := open.Case
	fmt.Fprintf(out, "\ncase %d, opened %s\n", open.ID, casework.Date(c.OpenedAt))
	fmt.Fprintf(out, "  reason    %x\n", c.Reason)
	switch {
	case c.Order == nil:
		fmt.Fprintln(out, "  order     none yet")
	case c.Court:
		fmt.Fprintf(out, "  order     %x, from a court or agency, the officers say\n", *c.Order)
	default:
		fmt.Fprintf(out, "  order     %x\n", *c.Order)
	}
	switch {
	case c.Appeal == nil:
		fmt.Fprintln(out, "  appeal    none yet")
	case c.Decision == nil:
		fmt.Fprintf(out, "  appeal    sent %s, no answer yet\n", casework.Date(c.AppealedAt))
	default:
		fmt.Fprintf(out, "  appeal    answered, and the case stays open\n  answer    %x\n", *c.Decision)
	}
	fmt.Fprintln(out, "  These are fingerprints. Ask the issuer for the documents themselves.")

	step, by := casework.Next(c, s.Config.AnswerTime, s.Now)
	about := fmt.Sprintf("--contract %s --case %d", rules, open.ID)
	switch step {
	case casework.TimeRanOut:
		fmt.Fprintf(out, "\n  The time has run out, so anyone can release the holder now:\n    casefreeze release-late %s --holder %s\n", about, holder)
	case casework.AnswerPending:
		fmt.Fprintf(out, "\n  The reviewer has until %s to answer.\n  After that anyone can release the holder.\n", casework.Date(by))
	case casework.OrderPending:
		fmt.Fprintf(out, "\n  If no order comes by %s, anyone can release the holder.\n", casework.Date(by))
	case casework.CourtOrder:
		fmt.Fprintln(out, "\n  Only two officers can release a holder frozen under a court order. An appeal goes on record.")
	case casework.Answered:
		fmt.Fprintln(out, "\n  Only two officers can release the holder now.")
	}
	if !casework.CanAppeal(c, s.Now) {
		return
	}
	if strkey.IsValidContractAddress(holder) {
		fmt.Fprintln(out, "\n  The holder is a contract, so the appeal has to be signed the way that contract signs. This\n  program cannot do that.")
		return
	}
	fmt.Fprintf(out, "\n  The holder can appeal, once for this case:\n    casefreeze appeal %s --appeal FILE\n", about)
	if c.Order == nil {
		fmt.Fprintln(out, "  An appeal sent before there is an order cannot be added to afterwards.")
	}
}

func runAppeal(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("appeal", errs)
	id := flags.Uint64("case", 0, "case number, which status shows")
	appealFile := flags.String("appeal", "", "your document saying why the freeze is wrong")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *id == 0 || *appealFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	appeal, err := fingerprintOf(*appealFile)
	if err != nil {
		return fail(err)
	}
	holder, err := needKey(holderKey, "the holder's")
	if err != nil {
		return fail(err)
	}
	// The holder is whoever signs, so a mistyped number cannot appeal someone else's case.
	about := casework.Target{Case: *id, Holder: holder.Address()}
	if err := casework.Appeal(ctx, client, client.Writer(holder), about, appeal); err != nil {
		return unsure(errs, err)
	}
	fmt.Fprintf(out, "the appeal is on case %d\nappeal  %x\n\n", *id, appeal)
	fmt.Fprintf(out, "Only this fingerprint went on the network. Send the document itself to the reviewer or the issuer,\n"+
		"and keep the exact file: a changed copy has another fingerprint.\n\nTo see when an answer is due:\n"+
		"  casefreeze status --contract %s --holder %s\n", target.rules, holder.Address())
	return exitComplete
}

func runReleaseLate(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("release-late", errs)
	about := caseFlags(flags)
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	if !named(about) {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	payer, err := needKey(holderKey, "the holder's, or any account's,")
	if err != nil {
		return failure(errs)(err)
	}
	after, err := casework.ReleaseLate(ctx, client, client.Writer(payer), payer.Address(), *about)
	if errors.Is(err, chain.ErrUnconfirmed) {
		return unsure(errs, err)
	}
	return standing(out, errs, target.rules, *about, after, err)
}

// unsure reports a failure, and what to do when it may have gone through all the same.
func unsure(errs io.Writer, err error) int {
	fmt.Fprintf(errs, "casefreeze: %v\n", err)
	switch {
	case errors.Is(err, chain.ErrUnconfirmed):
		fmt.Fprintln(errs, "It may have gone through. Wait two minutes, then look with status.")
	case errors.Is(err, contract.ErrAlreadyAppealed):
		fmt.Fprintln(errs, "There is one appeal for each case. status shows when an answer is due.")
	}
	return exitFailed
}
