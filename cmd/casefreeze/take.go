package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/casefreeze/kit/casework"
	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/amount"
)

// clawback takes tokens back under an ordered case. It cannot be undone, so it shows first.

// tokens is an amount given on the command line, kept in the token's smallest unit.
type tokens int64

func (t *tokens) String() string { return amount.StringFromInt64(int64(*t)) }

func (t *tokens) Set(text string) error {
	n, err := amount.ParseInt64(text)
	if err != nil || n <= 0 {
		return errors.New("write an amount above zero, such as 25 or 0.5")
	}
	*t = tokens(n)
	return nil
}

// amountFlag adds the flag that says how many tokens.
func amountFlag(flags *flag.FlagSet) *tokens {
	take := new(tokens)
	flags.Var(take, "amount", "how many tokens to take back")
	return take
}

func runClawback(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("clawback", errs)
	about := caseFlags(flags)
	take := amountFlag(flags)
	another := flags.Bool("another", false, "take more from a case that has had tokens taken")
	yes := flags.Bool("yes", false, "take them; without this, only show what would be taken")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if !named(about) || *take == 0 {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	call := contract.Clawback{Case: about.Case, Amount: int64(*take)}

	var officers contract.Taker
	if *yes {
		officer, err := needKey(officerKey, "the first officer's")
		if err != nil {
			return fail(err)
		}
		second, err := needKey(secondKey, "the second officer's")
		if err != nil {
			return fail(err)
		}
		call.Officer, call.Second = officer.Address(), second.Address()
		officers = client.Writer(officer, second)
	} else {
		// Looking needs no key: any two officers will do to ask the contract.
		config, err := client.Config(ctx)
		if err != nil {
			return fail(err)
		}
		if len(config.Officers) < 2 {
			return fail(errors.New("the contract names fewer than two officers"))
		}
		call.Officer, call.Second = config.Officers[0], config.Officers[1]
	}
	code, err := client.TokenCode(ctx)
	if err != nil {
		return fail(err)
	}

	if !*yes {
		now, err := casework.CanTake(ctx, client, about.Holder, call, *another)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "case %d, about %s\nto be taken             %s %s\nthe holder has          %s\nheld by open offers     %s\ntaken under this case   %s\n",
			about.Case, about.Holder, take, code, amount.StringFromInt64(now.Holding.Balance),
			amount.StringFromInt64(now.Holding.Offered), amount.StringFromInt64(now.Case.Taken))
		fmt.Fprintln(out, "\nNothing was taken. This cannot be undone: check the holder and the amount against the order,\nthen run again with --yes.")
		return exitComplete
	}
	after, err := casework.Take(ctx, client, officers, about.Holder, call, *another)
	return taken(out, errs, code, about.Holder, call, after, err)
}

// taken says what a clawback did.
func taken(out, errs io.Writer, code, holder string, call contract.Clawback, after casework.Taking, err error) int {
	switch {
	case errors.Is(err, casework.ErrUnread):
		fmt.Fprintf(errs, "casefreeze: %v\n", err)
		return exitIncomplete
	case errors.Is(err, chain.ErrUnconfirmed):
		fmt.Fprintf(errs, "casefreeze: %v\nTokens may have been taken. Wait two minutes, then run clawback without --yes: it says how much\nhas been taken under this case.\n", err)
		return exitFailed
	case err != nil:
		return failure(errs)(err)
	}
	fmt.Fprintf(out, "taken %s %s from %s\ncase %d stays open; taken under it so far: %s\nthe holder has %s left\n",
		amount.StringFromInt64(call.Amount), code, holder, call.Case,
		amount.StringFromInt64(after.Case.Taken), amount.StringFromInt64(after.Holding.Balance))
	return exitComplete
}

func runPrepareClawback(ctx context.Context, args []string, out, errs io.Writer) int {
	flags, target := newFlags("prepare-clawback", errs)
	officer := flags.String("officer", "", "first officer's account (G...)")
	second := flags.String("second", "", "second officer's account (G...)")
	about := caseFlags(flags)
	take := amountFlag(flags)
	another := flags.Bool("another", false, "take more from a case that has had tokens taken")
	outFile := flags.String("out", "", "file to write the request to")
	client, ok := target.client(flags, args, errs)
	if !ok {
		return exitFailed
	}
	fail := failure(errs)
	if *officer == "" || *second == "" || !named(about) || *take == 0 || *outFile == "" {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	asked := contract.Clawback{Officer: *officer, Second: *second, Case: about.Case, Amount: int64(*take)}
	if _, err := casework.CanTake(ctx, client, about.Holder, asked, *another); err != nil {
		return fail(err)
	}
	if err := writeRequest(ctx, client, out, asked, *outFile); err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "\nWritten to %s. Nothing is taken yet.\nSend it to the second officer.\n", *outFile)
	return exitComplete
}
