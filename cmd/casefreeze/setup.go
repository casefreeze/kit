package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/setup"
)

// accounts reads a list given as one argument, separated by commas.
func accounts(list string) []string {
	var out []string
	for _, account := range strings.Split(list, ",") {
		out = append(out, strings.TrimSpace(account))
	}
	return out
}

// setup puts a new deployment in place. Without --yes it only says what it would do.
func runSetup(ctx context.Context, args []string, out, errs io.Writer) int {
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	flags.SetOutput(errs)
	flags.Usage = func() { fmt.Fprint(errs, usage) }
	rpcURL := flags.String("rpc", chain.TestnetRPC, "Stellar RPC server")
	var req setup.Request
	flags.StringVar(&req.Code, "asset", "", "code of the token, such as FAIR")
	officers := flags.String("officers", "", "two or more officer accounts, separated by commas")
	flags.StringVar(&req.Reviewer, "reviewer", "", "account that answers appeals (G...)")
	flags.DurationVar(&req.EmergencyWindow, "emergency-window", 0, "how long a freeze lasts without an order, such as 72h")
	flags.DurationVar(&req.Cooldown, "cooldown", 0, "how long one officer waits to freeze the same holder again")
	flags.DurationVar(&req.AnswerTime, "answer-time", 0, "how long the reviewer has to answer an appeal, such as 120h")
	wasmFile := flags.String("wasm", "", "the built rules contract")
	yes := flags.Bool("yes", false, "do it; without this, only show what would be done")
	if err := flags.Parse(args); err != nil {
		return exitFailed
	}
	if req.Code == "" || *officers == "" || req.Reviewer == "" || *wasmFile == "" || flags.NArg() > 0 ||
		req.EmergencyWindow == 0 || req.Cooldown == 0 || req.AnswerTime == 0 {
		fmt.Fprint(errs, usage)
		return exitFailed
	}
	fail := failure(errs)
	req.Officers = accounts(*officers)
	var err error
	if req.Wasm, err = os.ReadFile(*wasmFile); err != nil {
		return fail(err)
	}
	issuer, err := needKey(issuerKey, "the issuer's")
	if err != nil {
		return fail(err)
	}

	deployer := chain.NewDeployer(*rpcURL, issuer)
	plan, err := setup.Look(ctx, deployer, req)
	if err != nil {
		return fail(err)
	}
	showPlan(out, plan)
	if len(plan.Steps) == 0 {
		// Nothing is left to send, so this only reads the result back.
		if err := setup.Apply(ctx, deployer, plan, func(setup.Step) {}); err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, "\nAll of it is already in place. Nothing was sent.")
		return exitComplete
	}
	if !*yes {
		fmt.Fprintln(out, "\nNothing was changed. Check the addresses and times, then run again with --yes.")
		return exitComplete
	}
	fmt.Fprintln(out)
	err = setup.Apply(ctx, deployer, plan, func(step setup.Step) { fmt.Fprintf(out, "done  %s\n", step) })
	if err != nil {
		fmt.Fprintf(errs, "casefreeze: %v\nRun the same command again: it carries on from what is there.\n", err)
		return exitFailed
	}
	fmt.Fprintf(out, "\nSet up. The rules contract is %s\n", plan.Rules)
	return exitComplete
}

func showPlan(out io.Writer, plan setup.Plan) {
	c := plan.Config
	seconds := func(n uint64) time.Duration { return time.Duration(n) * time.Second }
	fmt.Fprintf(out, "token           %s, issued by %s\nasset contract  %s\nrules contract  %s\n", plan.Code, plan.Issuer, c.Token, plan.Rules)
	for _, officer := range c.Officers {
		fmt.Fprintf(out, "officer         %s\n", officer)
	}
	fmt.Fprintf(out, "reviewer        %s\n", c.Reviewer)
	fmt.Fprintf(out, "a freeze without an order lasts    %s\none officer freezes again after    %s more\nan appeal must be answered in      %s, or anyone can release the holder\n",
		seconds(c.EmergencyWindow), seconds(c.Cooldown), seconds(c.AnswerTime))
	switch plan.ReviewerKeys {
	case 0:
		fmt.Fprintln(out, "\nNo single key of the reviewer's account is enough to sign for it. This kit signs with one key, so it\n"+
			"could not be used to answer an appeal.")
	case 1:
		fmt.Fprintln(out, "\nThe reviewer's account has one key that can sign. If it is lost, no appeal can be answered\n"+
			"and the token cannot be handed back. Add a spare key to that account.")
	}
	if len(c.Officers) == 2 {
		fmt.Fprintln(out, "\nOnly two officers. If either loses their key, no order can be attached, no freeze under an order can be\n"+
			"released by officers, and the token cannot be handed back. Name three or more.")
	}
	if len(plan.Steps) == 0 {
		return
	}
	fmt.Fprintln(out, "\nto do:")
	for i, step := range plan.Steps {
		fmt.Fprintf(out, "  %d. %s\n", i+1, step)
	}
	if slices.Contains(plan.Steps, setup.HandOver) {
		fmt.Fprintln(out, "\nOnce handed over, only two officers and the reviewer together can give the token back,\n"+
			"and only while no case is open.")
	}
}
