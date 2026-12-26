package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/casefreeze/kit/casework"
	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/freeze"
	"github.com/stellar/go-stellar-sdk/amount"
)

// prepare, prepare-release, prepare-clawback, approve and submit are a call that two officers make
// from two computers: an ordered freeze, a release or a clawback.

func readApproval(client *chain.Client, path string) (chain.Approval, contract.JointCall, error) {
	var none chain.Approval
	text, err := os.ReadFile(path)
	if err != nil {
		return none, nil, err
	}
	approval, err := chain.ParseApproval(string(text))
	if err != nil {
		return none, nil, fmt.Errorf("%s: %w", path, err)
	}
	asked, err := client.Inspect(approval)
	if err != nil {
		return none, nil, fmt.Errorf("%s: %w", path, err)
	}
	return approval, asked, nil
}

// describe prints what an approval is for. A release names only its case, so the holder is read from
// the contract; a case never changes whom it is about.
func describe(ctx context.Context, client *chain.Client, out io.Writer, joint contract.JointCall) error {
	switch call := joint.(type) {
	case contract.OrderedFreeze:
		court := "no"
		if call.Court {
			court = "YES: the reviewer cannot lift it, and an appeal does not delay taking tokens"
		}
		fmt.Fprintf(out, "freeze the holder  %s\nfirst officer      %s\nsecond officer     %s\nreason             %x\norder              %x\ncourt order        %s\n",
			call.Holder, call.Officer, call.Second, call.Reason, call.Order, court)
	case contract.Release:
		c, err := client.Case(ctx, call.Case)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "release case       %d\nabout the holder   %s\nfirst officer      %s\nsecond officer     %s\nreason it was opened %x\n",
			call.Case, c.Holder, call.Officer, call.Second, c.Reason)
	case contract.Clawback:
		c, err := client.Case(ctx, call.Case)
		if err != nil {
			return err
		}
		code, err := client.TokenCode(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "take tokens under  case %d\nfrom the holder    %s\namount             %s %s\nfirst officer      %s\nsecond officer     %s\nTaking tokens cannot be undone.\n",
			call.Case, c.Holder, amount.StringFromInt64(call.Amount), code, call.Officer, call.Second)
	}
	return nil
}

// writeRequest asks the contract about the call and writes what the second officer has to sign.
func writeRequest(ctx context.Context, client *chain.Client, out io.Writer, joint contract.JointCall, path string) error {
	approval, err := client.PrepareApproval(ctx, joint)
	if err != nil {
		return err
	}
	text, err := approval.Text()
	if err != nil {
		return err
	}
	if err := writeNew(path, text); err != nil {
		return err
	}
	return describe(ctx, client, out, joint)
}

// writeNew never writes over an existing file: it might be one that people have already signed.
func writeNew(path, text string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists; choose another name", path)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(file, text)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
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
	if err := writeRequest(ctx, client, out, asked, *outFile); err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "\nWritten to %s. Nothing is frozen yet.\nSend it, with both documents, to the second officer.\n", *outFile)
	return exitComplete
}

func runPrepareRelease(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("prepare-release", errs)
	officer := flags.String("officer", "", "first officer's account (G...)")
	second := flags.String("second", "", "second officer's account (G...)")
	about := caseFlags(flags)
	outFile := flags.String("out", "", "file to write the request to")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *officer == "" || *second == "" || !named(about) || *outFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	if _, err := casework.Find(ctx, client, *about); err != nil {
		return fail(err)
	}
	asked := contract.Release{Officer: *officer, Second: *second, Case: about.Case}
	if err := writeRequest(ctx, client, out, asked, *outFile); err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "\nWritten to %s. Nothing is released yet.\nSend it to the second officer.\n", *outFile)
	return exitComplete
}

// theirCheck is what the second officer compares the request with: their own documents for a
// freeze, the holder they mean to release for a release, and the holder and amount for a clawback.
type theirCheck struct {
	reasonFile, orderFile, holder string
	amount                        *tokens
}

// matches refuses to go on unless what the second officer holds agrees with the request. It says
// false, with no error, when what it needs was not given.
func (mine theirCheck) matches(ctx context.Context, client *chain.Client, out io.Writer, joint contract.JointCall) (bool, error) {
	switch call := joint.(type) {
	case contract.OrderedFreeze:
		if mine.reasonFile == "" || mine.orderFile == "" {
			return false, nil
		}
		for _, document := range []struct {
			name, path string
			want       contract.Fingerprint
		}{{"reason", mine.reasonFile, call.Reason}, {"order", mine.orderFile, call.Order}} {
			got, err := fingerprintOf(document.path)
			if err != nil {
				return false, err
			}
			if got != document.want {
				return false, fmt.Errorf("%s is not the %s document in this request; nothing was signed", document.path, document.name)
			}
		}
		fmt.Fprintln(out, "\nBoth documents match your copies.")
	case contract.Release:
		if mine.holder == "" {
			return false, nil
		}
		if _, err := casework.Find(ctx, client, casework.Target{Case: call.Case, Holder: mine.holder}); err != nil {
			return false, fmt.Errorf("%w; nothing was signed", err)
		}
		fmt.Fprintln(out, "\nThe case is about the holder you named.")
	case contract.Clawback:
		if mine.holder == "" || *mine.amount == 0 {
			return false, nil
		}
		if _, err := casework.Find(ctx, client, casework.Target{Case: call.Case, Holder: mine.holder}); err != nil {
			return false, fmt.Errorf("%w; nothing was signed", err)
		}
		if int64(*mine.amount) != call.Amount {
			return false, fmt.Errorf("this request takes %s, not %s; nothing was signed",
				amount.StringFromInt64(call.Amount), mine.amount)
		}
		fmt.Fprintln(out, "\nThe holder and the amount are the ones you named.")
	}
	return true, nil
}

func runApprove(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("approve", errs)
	requestFile := flags.String("request", "", "file from one of the prepare commands")
	var mine theirCheck
	flags.StringVar(&mine.reasonFile, "reason", "", "freeze: your copy of the document saying why")
	flags.StringVar(&mine.orderFile, "order", "", "freeze: your copy of the order")
	flags.StringVar(&mine.holder, "holder", "", "release and clawback: the holder you mean")
	mine.amount = amountFlag(flags)
	sign := flags.Bool("sign", false, "sign it; without this, only show and check")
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
	if err := describe(ctx, client, out, asked); err != nil {
		return fail(err)
	}
	checked, err := mine.matches(ctx, client, out, asked)
	if err != nil {
		return fail(err)
	}
	if !checked {
		return fail(errors.New("to approve a freeze give --reason and --order; a release, --holder; a clawback, --holder and --amount"))
	}
	if !*sign {
		fmt.Fprintf(out, "Nothing was signed. Check the holder above, then run again with --sign and your key in %s.\n", secondKey)
		return exitComplete
	}
	key, err := needKey(secondKey, "the second officer's")
	if err != nil {
		return fail(err)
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
	another := flags.Bool("another", false, "freeze: open a case although one is already open; clawback: take more")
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
	first, _ := asked.Officers()
	officer, err := keyFrom(officerKey)
	if err != nil {
		return fail(err)
	}
	if officer == nil || officer.Address() != first {
		return fail(fmt.Errorf("set %s to the secret key of the first officer, %s", officerKey, first))
	}
	writer := client.Writer(officer).WithApproval(approval)

	switch call := asked.(type) {
	case contract.OrderedFreeze:
		issuer, err := issuerStep(ctx, client)
		if err != nil {
			return fail(err)
		}
		request := freeze.Request{
			Officer: call.Officer, Second: call.Second, Holder: call.Holder,
			Reason: call.Reason, Order: &call.Order, Court: call.Court, Another: *another,
		}
		result, err := freeze.Run(ctx, client, writer, issuer, request)
		return report(out, errs, target.rules, request, result, err)
	case contract.Release:
		c, err := client.Case(ctx, call.Case)
		if err != nil {
			return fail(err)
		}
		about := casework.Target{Case: call.Case, Holder: c.Holder}
		after, err := casework.Release(ctx, client, writer, call.Officer, call.Second, about)
		return standing(out, errs, target.rules, about, after, err)
	case contract.Clawback:
		c, err := client.Case(ctx, call.Case)
		if err != nil {
			return fail(err)
		}
		code, err := client.TokenCode(ctx)
		if err != nil {
			return fail(err)
		}
		after, err := casework.Take(ctx, client, writer, c.Holder, call, *another)
		return taken(out, errs, code, c.Holder, call, after, err)
	default:
		return fail(fmt.Errorf("%s is not something this command sends", *requestFile))
	}
}
