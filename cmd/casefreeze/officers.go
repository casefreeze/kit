package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/keypair"
)

// prepare-officers, approve-officers and submit-officers change the officers. The file goes from
// person to person: the second officer, the reviewer and everyone who joins each sign their line.

// accounts reads a list given as one argument, separated by commas.
func accounts(list string) []string {
	var out []string
	for _, account := range strings.Split(list, ",") {
		out = append(out, strings.TrimSpace(account))
	}
	return out
}

// sameAccounts says whether two lists name the same accounts, in any order.
func sameAccounts(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func readRotation(client *chain.Client, path string) (chain.RotationFile, contract.Rotation, error) {
	var none chain.RotationFile
	text, err := os.ReadFile(path)
	if err != nil {
		return none, contract.Rotation{}, err
	}
	file, err := chain.ParseRotationFile(string(text))
	if err != nil {
		return none, contract.Rotation{}, fmt.Errorf("%s: %w", path, err)
	}
	rotation, err := client.InspectRotation(file)
	if err != nil {
		return none, contract.Rotation{}, fmt.Errorf("%s: %w", path, err)
	}
	return file, rotation, nil
}

// describeRotation prints who the officers would be, against who they are now.
func describeRotation(out io.Writer, rules string, now contract.Config, rotation contract.Rotation) {
	fmt.Fprintf(out, "change the officers of %s\nfirst officer      %s\nsecond officer     %s\nreviewer           %s\nofficers afterwards:\n",
		rules, rotation.Officer, rotation.Second, now.Reviewer)
	joining := rotation.Joining(now)
	for _, officer := range rotation.Officers {
		mark := ""
		if slices.Contains(joining, officer) {
			mark = "  (joins)"
		}
		fmt.Fprintf(out, "  %s%s\n", officer, mark)
	}
	if leaving := rotation.Leaving(now); len(leaving) > 0 {
		fmt.Fprintln(out, "no longer officers:")
		for _, officer := range leaving {
			fmt.Fprintf(out, "  %s\n", officer)
		}
	}
	if len(rotation.Officers) == 2 {
		fmt.Fprintln(out, "Only two officers: if either loses their key, no release, clawback or further change of officers is possible.")
	}
}

// stillToSign prints who the file is waiting for.
func stillToSign(out io.Writer, now contract.Config, rotation contract.Rotation, waiting []string) {
	fmt.Fprintln(out, "still to sign:")
	for _, account := range waiting {
		role := "joining officer"
		switch account {
		case rotation.Second:
			role = "second officer"
		case now.Reviewer:
			role = "reviewer"
		}
		fmt.Fprintf(out, "  %s  %s\n", account, role)
	}
}

func runPrepareOfficers(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("prepare-officers", errs)
	officer := flags.String("officer", "", "first officer's account (G...)")
	second := flags.String("second", "", "second officer's account (G...)")
	officers := flags.String("officers", "", "everyone who is an officer afterwards, separated by commas")
	outFile := flags.String("out", "", "file to write the change to")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *officer == "" || *second == "" || *officers == "" || *outFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	rotation := contract.Rotation{Officer: *officer, Second: *second, Officers: accounts(*officers)}
	file, err := client.PrepareRotation(ctx, rotation)
	if err != nil {
		return fail(err)
	}
	now, err := client.Config(ctx)
	if err != nil {
		return fail(err)
	}
	text, err := file.Text()
	if err != nil {
		return fail(err)
	}
	if err := writeNew(*outFile, text); err != nil {
		return fail(err)
	}
	waiting, err := file.Waiting()
	if err != nil {
		return fail(err)
	}
	describeRotation(out, target.rules, now, rotation)
	stillToSign(out, now, rotation, waiting)
	fmt.Fprintf(out, "\nWritten to %s. Nothing is changed yet.\nEach of them signs it in turn with approve-officers, then it comes back to you.\n", *outFile)
	return exitComplete
}

// onlyKey is the one key on this computer that can sign a change. One person, one key: two set at
// once would leave it unclear who is signing.
func onlyKey() (*keypair.Full, error) {
	var found *keypair.Full
	for _, env := range []string{secondKey, reviewerKey, officerKey} {
		key, err := keyFrom(env)
		if err != nil {
			return nil, err
		}
		if key == nil {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("set only one of %s, %s and %s, your own", secondKey, reviewerKey, officerKey)
		}
		found = key
	}
	if found == nil {
		return nil, fmt.Errorf("set %s, %s or %s to your secret key", secondKey, reviewerKey, officerKey)
	}
	return found, nil
}

func runApproveOfficers(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("approve-officers", errs)
	requestFile := flags.String("request", "", "file from prepare-officers")
	officers := flags.String("officers", "", "who you expect the officers to be afterwards, separated by commas")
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
	file, rotation, err := readRotation(client, *requestFile)
	if err != nil {
		return fail(err)
	}
	now, err := client.Config(ctx)
	if err != nil {
		return fail(err)
	}
	describeRotation(out, target.rules, now, rotation)
	if *officers == "" {
		return fail(errors.New("say who you expect the officers to be with --officers, from what you were told and not from this file"))
	}
	if !sameAccounts(accounts(*officers), rotation.Officers) {
		return fail(errors.New("these are not the officers you named; nothing was signed"))
	}
	if !*sign {
		fmt.Fprintln(out, "\nThese are the officers you named. Nothing was signed: run again with --sign and your own key.")
		return exitComplete
	}
	key, err := onlyKey()
	if err != nil {
		return fail(err)
	}
	signed, err := client.SignRotation(ctx, file, key)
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
	waiting, err := signed.Waiting()
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "\nSigned, and good for about three days.\n")
	if len(waiting) == 0 {
		fmt.Fprintf(out, "Everyone has signed. Send %s to the first officer, who runs submit-officers.\n", *requestFile)
		return exitComplete
	}
	stillToSign(out, now, rotation, waiting)
	fmt.Fprintf(out, "Pass %s on to the next of them.\n", *requestFile)
	return exitComplete
}

func runSubmitOfficers(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("submit-officers", errs)
	requestFile := flags.String("request", "", "file everyone else has signed")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *requestFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	file, rotation, err := readRotation(client, *requestFile)
	if err != nil {
		return fail(err)
	}
	waiting, err := file.Waiting()
	if err != nil {
		return fail(err)
	}
	if len(waiting) > 0 {
		now, err := client.Config(ctx)
		if err != nil {
			return fail(err)
		}
		stillToSign(errs, now, rotation, waiting)
		return fail(errors.New("not everyone has signed yet"))
	}
	officer, err := keyFrom(officerKey)
	if err != nil {
		return fail(err)
	}
	if officer == nil || officer.Address() != rotation.Officer {
		return fail(fmt.Errorf("set %s to the secret key of the first officer, %s", officerKey, rotation.Officer))
	}
	writer := client.Writer(officer).WithRotation(file)
	if err := writer.RotateOfficers(ctx, rotation.Officer, rotation.Second, rotation.Officers); err != nil {
		return fail(err)
	}
	after, err := client.Config(ctx)
	if err != nil {
		fmt.Fprintf(errs, "casefreeze: the change went through, but the officers could not be read back: %v\n", err)
		return exitIncomplete
	}
	if !sameAccounts(after.Officers, rotation.Officers) {
		fmt.Fprintln(errs, "casefreeze: the transaction went through, but the contract lists other officers; check it now")
		return exitIncomplete
	}
	fmt.Fprintln(out, "Changed. The officers are now:")
	for _, account := range after.Officers {
		fmt.Fprintf(out, "  %s\n", account)
	}
	return exitComplete
}
