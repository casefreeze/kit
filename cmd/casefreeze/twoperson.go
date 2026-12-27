package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/casefreeze/kit/casework"
	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/freeze"
	"github.com/stellar/go-stellar-sdk/keypair"
)

// prepare, prepare-release, prepare-hand-back, approve and submit are a call that several people make
// from their own computers: an ordered freeze or a release by two officers, or a hand-back by two
// officers and the reviewer.

func readApproval(ctx context.Context, client *chain.Client, path string) (chain.Approval, contract.JointCall, error) {
	var none chain.Approval
	text, err := os.ReadFile(path)
	if err != nil {
		return none, nil, err
	}
	approval, err := chain.ParseApproval(string(text))
	if err != nil {
		return none, nil, fmt.Errorf("%s: %w", path, err)
	}
	asked, err := client.Inspect(ctx, approval)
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
			court = "YES: the reviewer cannot lift it"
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
	case contract.HandBack:
		return describeHandBack(ctx, client, out, call)
	}
	return nil
}

// writeRequest asks the contract about the call and writes what the others have to sign.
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

// theirCheck is what the person who signs compares the request with: their own documents for a
// freeze, the holder they mean to release for a release, and the token for a hand-back.
type theirCheck struct{ reasonFile, orderFile, holder, asset string }

// matches refuses to go on unless what the signer holds agrees with the request. It says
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
	case contract.HandBack:
		if mine.asset == "" {
			return false, nil
		}
		token, err := client.TokenName(ctx)
		if err != nil {
			return false, err
		}
		if mine.asset != token {
			return false, fmt.Errorf("this is about the token %s, not the one you named; nothing was signed", token)
		}
		fmt.Fprintln(out, "\nThis is the token you named.")
	}
	return true, nil
}

func runApprove(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("approve", errs)
	requestFile := flags.String("request", "", "file from one of the prepare commands")
	var mine theirCheck
	flags.StringVar(&mine.reasonFile, "reason", "", "freeze: your copy of the document saying why")
	flags.StringVar(&mine.orderFile, "order", "", "freeze: your copy of the order")
	flags.StringVar(&mine.holder, "holder", "", "release: the holder you mean")
	flags.StringVar(&mine.asset, "asset", "", "hand-back: the token you mean (CODE:ISSUER)")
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
	approval, asked, err := readApproval(ctx, client, *requestFile)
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
		return fail(errors.New("to approve a freeze give --reason and --order; a release, --holder; a hand-back, --asset"))
	}
	_, back := asked.(contract.HandBack)
	if !*sign {
		if back {
			fmt.Fprintf(out, "Nothing was signed. Run again with --sign and your key, in %s if you are the second officer\nor %s if you are the reviewer.\n", secondKey, reviewerKey)
		} else {
			fmt.Fprintf(out, "Nothing was signed. Check the holder above, then run again with --sign and your key in %s.\n", secondKey)
		}
		return exitComplete
	}
	var key *keypair.Full
	if back {
		key, err = handBackKey()
	} else {
		key, err = needKey(secondKey, "the second officer's")
	}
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
	if !back {
		fmt.Fprintf(out, "Signed, and good for about a day. Send %s back to the first officer.\n", *requestFile)
		return exitComplete
	}
	waiting, err := signed.Waiting()
	if err != nil {
		return fail(err)
	}
	fmt.Fprintln(out, "Signed, and good for about three days.")
	if len(waiting) > 0 {
		fmt.Fprintf(out, "Send %s on to %s, who has not signed yet.\n", *requestFile, strings.Join(waiting, " and "))
		return exitComplete
	}
	fmt.Fprintf(out, "Everyone has signed. Send %s to the first officer, who runs submit.\n", *requestFile)
	return exitComplete
}

func runSubmit(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("submit", errs)
	requestFile := flags.String("request", "", "file that the others have signed")
	another := flags.Bool("another", false, "freeze: open a case although one is already open")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *requestFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	approval, asked, err := readApproval(ctx, client, *requestFile)
	if err != nil {
		return fail(err)
	}
	waiting, err := approval.Waiting()
	if err != nil {
		return fail(err)
	}
	if len(waiting) > 0 {
		return fail(fmt.Errorf("%s has not signed this yet", strings.Join(waiting, " and ")))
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
	case contract.HandBack:
		return sendHandBack(ctx, client, writer, call, out, errs)
	default:
		return fail(fmt.Errorf("%s is not something this command sends", *requestFile))
	}
}
