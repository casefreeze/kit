package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/freeze"
	"github.com/casefreeze/kit/trustline"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/strkey"
)

const (
	exitComplete   = 0
	exitIncomplete = 1
)

// frozenAccount is what a complete freeze of an account came to.
const frozenAccount = "frozen completely: the tokens in the account cannot be sent, earlier offers are gone, " +
	"and the trustline cannot be deleted"

// revoker is the second step with one issuer key.
type revoker struct {
	client *chain.Client
	issuer *keypair.Full
}

func (r revoker) FullRevoke(ctx context.Context, holder string) error {
	return r.client.FullRevoke(ctx, r.issuer, holder)
}

// issuerStep checks the issuer key before anything is sent, so a wrong key cannot leave a case half
// frozen. It returns nil when no issuer key was given.
func issuerStep(ctx context.Context, client *chain.Client) (freeze.Revoker, error) {
	key, err := keyFrom(issuerKey)
	if err != nil || key == nil {
		return nil, err
	}
	issuer, err := client.Issuer(ctx)
	if err != nil {
		return nil, err
	}
	if key.Address() != issuer {
		return nil, fmt.Errorf("%s is not the issuer of this token (%s)", issuerKey, issuer)
	}
	return revoker{client, key}, nil
}

func runFreeze(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("freeze", errs)
	holder := flags.String("holder", "", "account or contract to freeze (G... or C...)")
	reasonFile := flags.String("reason", "", "document saying why")
	orderFile := flags.String("order", "", "order document; needs a second officer")
	court := flags.Bool("court", false, "the order is from a court or agency")
	another := flags.Bool("another", false, "open a case although one is already open")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *holder == "" || *reasonFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}

	request := freeze.Request{Holder: *holder, Court: *court, Another: *another}
	var err error
	if request.Reason, err = fingerprintOf(*reasonFile); err != nil {
		return fail(err)
	}
	officer, err := keyFrom(officerKey)
	if err != nil {
		return fail(err)
	}
	if officer == nil {
		return fail(fmt.Errorf("set %s to the officer's secret key", officerKey))
	}
	request.Officer = officer.Address()
	keys := []*keypair.Full{officer}
	if *orderFile != "" {
		order, err := fingerprintOf(*orderFile)
		if err != nil {
			return fail(err)
		}
		second, err := keyFrom(secondKey)
		if err != nil {
			return fail(err)
		}
		if second == nil {
			return fail(fmt.Errorf("an order needs two officers: set %s", secondKey))
		}
		request.Order, request.Second = &order, second.Address()
		keys = append(keys, second)
	}
	second, err := issuerStep(ctx, client)
	if err != nil {
		return fail(err)
	}

	result, err := freeze.Run(ctx, client, client.Writer(keys...), second, request)
	return report(out, errs, target.rules, request, result, err)
}

// report says what a freeze did, and what is still to do.
func report(out, errs io.Writer, rules string, request freeze.Request, result freeze.Result, err error) int {
	if result.Case == 0 {
		if errors.Is(err, freeze.ErrAlreadyOpen) {
			err = fmt.Errorf("%w with --another", err)
		}
		return failure(errs)(err)
	}
	fmt.Fprintf(out, "case %d is open for %s\nreason  %x\n", result.Case, request.Holder, request.Reason)
	if request.Order != nil {
		fmt.Fprintf(out, "order   %x\n", *request.Order)
	}
	if err != nil {
		fmt.Fprintf(errs, "casefreeze: %v\n", err)
	}
	if err == nil && result.Complete() {
		if strkey.IsValidContractAddress(request.Holder) {
			// The asset contract's flag covers both ways, and a contract has no offers.
			fmt.Fprintln(out, "frozen completely: the contract can neither send nor receive")
			return exitComplete
		}
		fmt.Fprintln(out, frozenAccount)
		return exitComplete
	}
	finish := fmt.Sprintf("with the issuer's key in %s:\n  casefreeze revoke --contract %s --holder %s\n",
		issuerKey, rules, request.Holder)
	switch {
	case errors.Is(err, freeze.ErrUnread) || errors.Is(err, chain.ErrUnconfirmed):
		// The state in the result is the one from before the revoke, so nothing is claimed from it.
		fmt.Fprint(out, "NOT confirmed: the second step may have gone through. This checks, and sends it only if needed, "+finish)
	case result.State == trustline.Limited:
		fmt.Fprint(out, "NOT complete: any offers the holder made earlier can still be taken, and tokens they\nput in a liquidity pool can still be bought.\n")
		if result.Deletable {
			fmt.Fprint(out, "The trustline is empty, so the holder can also delete it, and the freeze with it.\n")
		}
		fmt.Fprint(out, "Finish "+finish)
	case result.Deletable:
		fmt.Fprint(out, "NOT complete: the trustline is empty, so the holder can delete it. Try again "+finish)
	default:
		fmt.Fprintln(out, "NOT complete: check the holder with watch")
	}
	return exitIncomplete
}

// failure prints an error and gives the exit code for it.
func failure(errs io.Writer) func(error) int {
	return func(err error) int {
		fmt.Fprintf(errs, "casefreeze: %v\n", err)
		return exitFailed
	}
}

func runRevoke(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("revoke", errs)
	holder := flags.String("holder", "", "account under an open case (G...)")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *holder == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	second, err := issuerStep(ctx, client)
	if err != nil {
		return fail(err)
	}
	if second == nil {
		return fail(fmt.Errorf("set %s to the issuer's secret key", issuerKey))
	}
	sent, err := freeze.Finish(ctx, client, second, *holder)
	if errors.Is(err, freeze.ErrUnread) || errors.Is(err, freeze.ErrDeletable) {
		fmt.Fprintf(errs, "casefreeze: %v\n", err)
		return exitIncomplete
	}
	if err != nil {
		return fail(err)
	}
	if !sent {
		fmt.Fprintln(out, "already frozen completely; nothing was sent")
		return exitComplete
	}
	fmt.Fprintln(out, frozenAccount)
	return exitComplete
}
