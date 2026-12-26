package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/freeze"
)

// prepare, approve and submit are an ordered freeze made by two officers on two computers.

func readApproval(client *chain.Client, path string) (chain.Approval, contract.OrderedFreeze, error) {
	var none chain.Approval
	text, err := os.ReadFile(path)
	if err != nil {
		return none, contract.OrderedFreeze{}, err
	}
	approval, err := chain.ParseApproval(string(text))
	if err != nil {
		return none, contract.OrderedFreeze{}, fmt.Errorf("%s: %w", path, err)
	}
	asked, err := client.Inspect(approval)
	if err != nil {
		return none, contract.OrderedFreeze{}, fmt.Errorf("%s: %w", path, err)
	}
	return approval, asked, nil
}

func describe(out io.Writer, asked contract.OrderedFreeze) {
	court := "no"
	if asked.Court {
		court = "YES: the reviewer cannot lift it, and an appeal does not delay taking tokens"
	}
	fmt.Fprintf(out, "freeze the holder  %s\nfirst officer      %s\nsecond officer     %s\nreason             %x\norder              %x\ncourt order        %s\n",
		asked.Holder, asked.Officer, asked.Second, asked.Reason, asked.Order, court)
}

func runPrepare(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("prepare", errs)
	officer := flags.String("officer", "", "first officer's account (G...)")
	second := flags.String("second", "", "second officer's account (G...)")
	holder := flags.String("holder", "", "account to freeze (G...)")
	reasonFile := flags.String("reason", "", "document saying why")
	orderFile := flags.String("order", "", "order document")
	court := flags.Bool("court", false, "the order is from a court or agency")
	outFile := flags.String("out", "", "file to write the request to")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *officer == "" || *second == "" || *holder == "" || *reasonFile == "" || *orderFile == "" || *outFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	asked := contract.OrderedFreeze{Officer: *officer, Second: *second, Holder: *holder, Court: *court}
	var err error
	if asked.Reason, err = fingerprintOf(*reasonFile); err != nil {
		return fail(err)
	}
	if asked.Order, err = fingerprintOf(*orderFile); err != nil {
		return fail(err)
	}
	approval, err := client.PrepareApproval(ctx, asked)
	if err != nil {
		return fail(err)
	}
	text, err := approval.Text()
	if err != nil {
		return fail(err)
	}
	// Never over an existing file: it might be an approval someone has already signed.
	file, err := os.OpenFile(*outFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			err = fmt.Errorf("%s already exists; choose another name", *outFile)
		}
		return fail(err)
	}
	_, err = fmt.Fprintln(file, text)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fail(err)
	}
	describe(out, asked)
	fmt.Fprintf(out, "\nWritten to %s. Nothing is frozen yet.\nSend it, with both documents, to the second officer.\n", *outFile)
	return exitComplete
}

func runApprove(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("approve", errs)
	requestFile := flags.String("request", "", "file from prepare")
	reasonFile := flags.String("reason", "", "your copy of the document saying why")
	orderFile := flags.String("order", "", "your copy of the order")
	sign := flags.Bool("sign", false, "sign it; without this, only show and check")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *requestFile == "" || *reasonFile == "" || *orderFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	approval, asked, err := readApproval(client, *requestFile)
	if err != nil {
		return fail(err)
	}
	describe(out, asked)
	// The second officer vouches for the documents they hold, so these must be the ones in the request.
	for _, document := range []struct {
		name, path string
		want       contract.Fingerprint
	}{{"reason", *reasonFile, asked.Reason}, {"order", *orderFile, asked.Order}} {
		got, err := fingerprintOf(document.path)
		if err != nil {
			return fail(err)
		}
		if got != document.want {
			return fail(fmt.Errorf("%s is not the %s document in this request; nothing was signed", document.path, document.name))
		}
	}
	fmt.Fprintln(out, "\nBoth documents match your copies.")
	if !*sign {
		fmt.Fprintf(out, "Nothing was signed. Check the holder above, then run again with --sign and your key in %s.\n", secondKey)
		return exitComplete
	}
	key, err := keyFrom(secondKey)
	if err != nil {
		return fail(err)
	}
	if key == nil {
		return fail(fmt.Errorf("set %s to the second officer's secret key", secondKey))
	}
	signed, err := client.SignApproval(ctx, approval, key)
	if err != nil {
		return fail(err)
	}
	text, err := signed.Text()
	if err != nil {
		return fail(err)
	}
	if err := os.WriteFile(*requestFile, []byte(text+"\n"), 0o644); err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "Signed, and good for about a day. Send %s back to the first officer.\n", *requestFile)
	return exitComplete
}

func runSubmit(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("submit", errs)
	requestFile := flags.String("request", "", "approved file from the second officer")
	another := flags.Bool("another", false, "open a case although one is already open")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *requestFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	approval, asked, err := readApproval(client, *requestFile)
	if err != nil {
		return fail(err)
	}
	if !approval.Signed() {
		return fail(errors.New("the second officer has not signed this yet"))
	}
	officer, err := keyFrom(officerKey)
	if err != nil {
		return fail(err)
	}
	if officer == nil || officer.Address() != asked.Officer {
		return fail(fmt.Errorf("set %s to the secret key of the first officer, %s", officerKey, asked.Officer))
	}
	second, err := issuerStep(ctx, client)
	if err != nil {
		return fail(err)
	}
	request := freeze.Request{
		Officer: asked.Officer, Second: asked.Second, Holder: asked.Holder,
		Reason: asked.Reason, Order: &asked.Order, Court: asked.Court, Another: *another,
	}
	result, err := freeze.Run(ctx, client, client.Writer(officer).WithApproval(approval), second, request)
	return report(out, errs, target.rules, request, result, err)
}
