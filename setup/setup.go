// Package setup puts a new deployment in place: the issuer's flags, the token's asset contract, the
// rules contract, and last the step that hands the token over to it.
//
// It looks at what is already there before doing anything, so it can be run again after a failure,
// and it never hands a token to a contract it has not read back first.
package setup

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/casefreeze/kit/account"
	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/strkey"
)

// Chain is what a setup reads and does, with the issuer's key.
type Chain interface {
	Issuer() string
	Account(ctx context.Context, address string) (account.State, error)
	EnableClawback(ctx context.Context) error

	TokenAddress(code string) (string, error)
	DeployToken(ctx context.Context, code string) error
	TokenAdmin(ctx context.Context, token string) (string, error)
	SetAdmin(ctx context.Context, token, admin string) error

	Exists(ctx context.Context, address string) (bool, error)
	Uploaded(ctx context.Context, hash [32]byte) (bool, error)
	Upload(ctx context.Context, wasm []byte) error
	RulesAddress(hash [32]byte, config contract.Config) (string, error)
	Deploy(ctx context.Context, hash [32]byte, config contract.Config) error
	Config(ctx context.Context, rules string) (contract.Config, error)
}

// Request is what the issuer chooses. All of it except the code is fixed once the contract exists.
type Request struct {
	Code     string
	Officers []string
	Reviewer string
	// EmergencyWindow, Cooldown, Notice and AnswerTime are as in contract.Config, in whole seconds.
	EmergencyWindow, Cooldown, Notice, AnswerTime time.Duration
	// Wasm is the built rules contract.
	Wasm []byte
}

// Step is one thing that still has to be done.
type Step string

const (
	EnableClawback Step = "let the issuer freeze holders and take tokens back"
	CreateToken    Step = "create the token's asset contract"
	UploadCode     Step = "upload the rules contract's code"
	CreateRules    Step = "create the rules contract"
	HandOver       Step = "hand the token over to the rules contract"
)

// Plan is what a setup would do, worked out from what is on the chain.
type Plan struct {
	Code, Issuer, Rules string
	// Config is what the rules contract will say about itself. Config.Token is the asset contract.
	Config contract.Config
	// ReviewerKeys is how many keys can each sign for the reviewer by themselves.
	ReviewerKeys int
	// Steps is what is left, in order. Empty means it is all in place.
	Steps []Step

	wasm []byte
	hash [32]byte
}

var assetCode = regexp.MustCompile(`^[a-zA-Z0-9]{1,12}$`)

// check refuses what the contract would refuse, and what is only likely to be a mistake, before
// anything is read or sent.
func check(req Request) error {
	switch {
	case !assetCode.MatchString(req.Code):
		return errors.New("an asset code is 1 to 12 letters or digits")
	case len(req.Officers) < 2:
		return errors.New("there have to be at least two officers")
	case !bytesLookLikeWasm(req.Wasm):
		return errors.New("that file is not a built contract (.wasm)")
	}
	seen := map[string]bool{}
	for _, officer := range req.Officers {
		if !strkey.IsValidEd25519PublicKey(officer) {
			return fmt.Errorf("officer %q is not an account address (G...)", officer)
		}
		if seen[officer] {
			return fmt.Errorf("officer %s is listed twice", officer)
		}
		seen[officer] = true
	}
	if !strkey.IsValidEd25519PublicKey(req.Reviewer) {
		return fmt.Errorf("the reviewer %q is not an account address (G...)", req.Reviewer)
	}
	if seen[req.Reviewer] {
		return errors.New("the reviewer cannot also be an officer")
	}
	for name, d := range map[string]time.Duration{
		"emergency window": req.EmergencyWindow, "cooldown": req.Cooldown, "notice": req.Notice,
		"answer time": req.AnswerTime,
	} {
		if d < time.Second || d%time.Second != 0 {
			return fmt.Errorf("the %s has to be at least one second, in whole seconds", name)
		}
	}
	return nil
}

func bytesLookLikeWasm(b []byte) bool { return strings.HasPrefix(string(b), "\x00asm") }

// independent refuses a reviewer whose account an officer or the issuer can sign for.
func independent(reviewer account.State, others []string) error {
	for _, key := range others {
		if reviewer.Keys[key] > 0 {
			return fmt.Errorf("the reviewer's account lets %s sign for it, which is an officer's or the issuer's key; "+
				"the reviewer would not be independent", key)
		}
	}
	return nil
}

// Look works out what a setup has left to do. It changes nothing.
func Look(ctx context.Context, chain Chain, req Request) (Plan, error) {
	var none Plan
	if err := check(req); err != nil {
		return none, err
	}
	plan := Plan{Code: req.Code, Issuer: chain.Issuer(), wasm: req.Wasm, hash: sha256.Sum256(req.Wasm)}

	issuer, err := chain.Account(ctx, plan.Issuer)
	if err != nil {
		return none, err
	}
	if !issuer.Exists {
		return none, fmt.Errorf("the issuer's account %s does not exist on testnet", plan.Issuer)
	}
	flagsSet := issuer.Revocable && issuer.Clawback
	if !flagsSet && issuer.Immutable {
		return none, errors.New("the issuer's flags are locked (immutable) without clawback, so this token cannot be used")
	}
	// An address typed wrongly is usually one with no account.
	for _, address := range append(slices.Clone(req.Officers), req.Reviewer) {
		state, err := chain.Account(ctx, address)
		if err != nil {
			return none, err
		}
		if !state.Exists {
			return none, fmt.Errorf("there is no account %s on testnet; check the address, or fund it", address)
		}
		if address == req.Reviewer {
			if err := independent(state, append(slices.Clone(req.Officers), plan.Issuer)); err != nil {
				return none, err
			}
			plan.ReviewerKeys = state.AloneKeys()
		}
	}

	token, err := chain.TokenAddress(req.Code)
	if err != nil {
		return none, err
	}
	// Sorted, so that the same people given in another order are the same setup.
	officers := slices.Clone(req.Officers)
	slices.Sort(officers)
	plan.Config = contract.Config{
		Token: token, Officers: officers, Reviewer: req.Reviewer,
		EmergencyWindow: uint64(req.EmergencyWindow / time.Second),
		Cooldown:        uint64(req.Cooldown / time.Second),
		Notice:          uint64(req.Notice / time.Second),
		AnswerTime:      uint64(req.AnswerTime / time.Second),
	}
	if plan.Rules, err = chain.RulesAddress(plan.hash, plan.Config); err != nil {
		return none, err
	}

	tokenExists, err := chain.Exists(ctx, token)
	if err != nil {
		return none, err
	}
	handedOver := false
	if tokenExists {
		admin, err := chain.TokenAdmin(ctx, token)
		if err != nil {
			return none, err
		}
		switch admin {
		case plan.Rules:
			handedOver = true
		case plan.Issuer:
		default:
			return none, fmt.Errorf("this token is already run by %s; this command will not take it from there "+
				"(if that is from an earlier setup, something given now differs from it)", admin)
		}
	}
	rulesExists, err := chain.Exists(ctx, plan.Rules)
	if err != nil {
		return none, err
	}

	if !flagsSet {
		plan.Steps = append(plan.Steps, EnableClawback)
	}
	if !tokenExists {
		plan.Steps = append(plan.Steps, CreateToken)
	}
	if !rulesExists {
		uploaded, err := chain.Uploaded(ctx, plan.hash)
		if err != nil {
			return none, err
		}
		if !uploaded {
			plan.Steps = append(plan.Steps, UploadCode)
		}
		plan.Steps = append(plan.Steps, CreateRules)
	}
	if !handedOver {
		plan.Steps = append(plan.Steps, HandOver)
	}
	return plan, nil
}

// Apply does what is left, telling done about each step that went through, and reads the result back.
func Apply(ctx context.Context, chain Chain, plan Plan, done func(Step)) error {
	for _, step := range plan.Steps {
		var err error
		switch step {
		case EnableClawback:
			err = chain.EnableClawback(ctx)
		case CreateToken:
			err = chain.DeployToken(ctx, plan.Code)
		case UploadCode:
			err = chain.Upload(ctx, plan.wasm)
		case CreateRules:
			err = chain.Deploy(ctx, plan.hash, plan.Config)
		case HandOver:
			// Handing over cannot be undone without the officers, so look at who gets it first.
			if err = matches(ctx, chain, plan); err == nil {
				err = chain.SetAdmin(ctx, plan.Config.Token, plan.Rules)
			}
		default:
			err = errors.New("unknown step")
		}
		if err != nil {
			return fmt.Errorf("could not %s: %w", step, err)
		}
		done(step)
	}
	if err := matches(ctx, chain, plan); err != nil {
		return err
	}
	admin, err := chain.TokenAdmin(ctx, plan.Config.Token)
	if err != nil {
		return err
	}
	if admin != plan.Rules {
		return fmt.Errorf("the token is run by %s and not by the rules contract", admin)
	}
	return nil
}

// matches checks that the rules contract exists and was set up as planned.
func matches(ctx context.Context, chain Chain, plan Plan) error {
	got, err := chain.Config(ctx, plan.Rules)
	if err != nil {
		return fmt.Errorf("the rules contract could not be read: %w", err)
	}
	want := plan.Config
	if got.Token != want.Token || got.Reviewer != want.Reviewer || !slices.Equal(got.Officers, want.Officers) ||
		got.EmergencyWindow != want.EmergencyWindow || got.Cooldown != want.Cooldown || got.Notice != want.Notice || got.AnswerTime != want.AnswerTime {
		return errors.New("the rules contract is not set up as planned; the token was not handed to it")
	}
	return nil
}
