package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/keypair"
)

// A hand-back gives the token to its issuer again. prepare-hand-back starts it here; approve and
// submit carry it on, as they do for a freeze or a release.

func describeHandBack(ctx context.Context, client *chain.Client, out io.Writer, call contract.HandBack) error {
	token, err := client.TokenName(ctx)
	if err != nil {
		return err
	}
	config, err := client.Config(ctx)
	if err != nil {
		return err
	}
	code, _, _ := strings.Cut(token, ":")
	fmt.Fprintf(out, "hand back the token %s\nto its issuer       %s\nfirst officer       %s\nsecond officer      %s\nreviewer            %s\n"+
		"Afterwards the officers can freeze nobody, and the issuer alone decides, until setup is run again.\n",
		code, call.Issuer, call.Officer, call.Second, config.Reviewer)
	return nil
}

func runPrepareHandBack(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("prepare-hand-back", errs)
	officer := flags.String("officer", "", "first officer's account (G...)")
	second := flags.String("second", "", "second officer's account (G...)")
	outFile := flags.String("out", "", "file to write the request to")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *officer == "" || *second == "" || *outFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	issuer, err := client.Issuer(ctx)
	if err != nil {
		return fail(err)
	}
	asked := contract.HandBack{Officer: *officer, Second: *second, Issuer: issuer}
	if err := writeRequest(ctx, client, out, asked, *outFile); err != nil {
		if errors.Is(err, contract.ErrCasesOpen) {
			err = fmt.Errorf("%w; watch says how many, and each has to be closed first", err)
		}
		return fail(err)
	}
	fmt.Fprintf(out, "\nWritten to %s. Nothing is handed back yet.\nThe second officer and the reviewer each sign it with approve, one after the other. Then it comes back to you.\n", *outFile)
	return exitComplete
}

// handBackKey is the key of whoever signs a hand-back at this computer. With both set it would be
// unclear who is signing.
func handBackKey() (*keypair.Full, error) {
	second, err := keyFrom(secondKey)
	if err != nil {
		return nil, err
	}
	reviewer, err := keyFrom(reviewerKey)
	if err != nil {
		return nil, err
	}
	switch {
	case second != nil && reviewer != nil:
		return nil, fmt.Errorf("set only one of %s and %s, your own", secondKey, reviewerKey)
	case second != nil:
		return second, nil
	case reviewer != nil:
		return reviewer, nil
	}
	return nil, fmt.Errorf("set %s to your secret key if you are the second officer, or %s if you are the reviewer", secondKey, reviewerKey)
}

func sendHandBack(ctx context.Context, client *chain.Client, writer contract.HanderBack, call contract.HandBack, out, errs io.Writer) int {
	if err := writer.HandBack(ctx, call.Officer, call.Second); err != nil {
		return failure(errs)(err)
	}
	admin, err := client.TokenAdmin(ctx)
	if err != nil {
		fmt.Fprintf(errs, "casefreeze: it was sent and accepted, but who runs the token now could not be read: %v\n", err)
		return exitIncomplete
	}
	if admin != call.Issuer {
		fmt.Fprintf(errs, "casefreeze: it was sent and accepted, but the token takes orders from %s; check it now\n", admin)
		return exitIncomplete
	}
	fmt.Fprintf(out, "Handed back. The token takes its orders from its issuer again, %s.\n"+
		"The old cases can still be read in this contract. To put other officers in place, the issuer runs setup.\n", admin)
	return exitComplete
}
