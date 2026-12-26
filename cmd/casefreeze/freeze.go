package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/freeze"
	"github.com/casefreeze/kit/trustline"
	"github.com/stellar/go-stellar-sdk/keypair"
)

// Keys come from the environment, never from the command line, which shells keep in their history.
const (
	officerKey = "CASEFREEZE_OFFICER_KEY"
	secondKey  = "CASEFREEZE_SECOND_KEY"
	issuerKey  = "CASEFREEZE_ISSUER_KEY"
)

const (
	exitComplete   = 0
	exitIncomplete = 1
)

// keyFrom reads a secret key. Its errors never repeat what was read.
func keyFrom(env string) (*keypair.Full, error) {
	value := os.Getenv(env)
	if value == "" {
		return nil, nil
	}
	key, err := keypair.ParseFull(value)
	if err != nil {
		return nil, fmt.Errorf("%s does not hold a secret key", env)
	}
	return key, nil
}

// fingerprintOf hashes a document. Only the hash leaves this machine.
func fingerprintOf(path string) (contract.Fingerprint, error) {
	file, err := os.Open(path)
	if err != nil {
		return contract.Fingerprint{}, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return contract.Fingerprint{}, err
	}
	if size == 0 {
		return contract.Fingerprint{}, fmt.Errorf("%s is empty", path)
	}
	return contract.Fingerprint(hash.Sum(nil)), nil
}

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
	holder := flags.String("holder", "", "account to freeze (G...)")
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
		fmt.Fprintln(out, "frozen completely: the holder cannot send, and earlier offers are gone")
		return exitComplete
	}
	if result.State == trustline.Limited {
		fmt.Fprintf(out, "NOT complete: any offers the holder made earlier can still be taken.\n"+
			"Finish with the issuer's key in %s:\n  casefreeze revoke --contract %s --holder %s\n",
			issuerKey, rules, request.Holder)
	} else {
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
	if err != nil {
		return fail(err)
	}
	if !sent {
		fmt.Fprintln(out, "already frozen completely; nothing was sent")
		return exitComplete
	}
	fmt.Fprintln(out, "frozen completely: the holder cannot send, and earlier offers are gone")
	return exitComplete
}
