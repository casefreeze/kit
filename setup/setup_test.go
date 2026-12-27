package setup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/casefreeze/kit/account"
	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/keypair"
)

var ctx = context.Background()

const (
	token = "TOKEN"
	rules = "RULES"
)

// stand is a chain in memory.
type stand struct {
	issuer   string
	accounts map[string]account.State
	deployed map[string]bool
	admin    string
	config   contract.Config
	uploaded bool
	done     []Step
	fails    Step
	// spoil changes what the rules contract says about its setup.
	spoil      func(*contract.Config)
	keepsAdmin bool // handing over goes through and changes nothing
}

func (s *stand) run(step Step) error {
	if s.fails == step {
		return errors.New("the network said no")
	}
	s.done = append(s.done, step)
	return nil
}

func (s *stand) Issuer() string { return s.issuer }
func (s *stand) Account(_ context.Context, a string) (account.State, error) {
	return s.accounts[a], nil
}
func (s *stand) AllowFreezing(context.Context) error {
	err := s.run(AllowFreezing)
	if err == nil {
		s.accounts[s.issuer] = account.State{Exists: true, Revocable: true}
	}
	return err
}
func (s *stand) TokenAddress(string) (string, error) { return token, nil }
func (s *stand) DeployToken(context.Context, string) error {
	err := s.run(CreateToken)
	if err == nil {
		s.deployed[token], s.admin = true, s.issuer
	}
	return err
}
func (s *stand) TokenAdmin(context.Context, string) (string, error) { return s.admin, nil }
func (s *stand) SetAdmin(_ context.Context, _, admin string) error {
	err := s.run(HandOver)
	if err == nil && !s.keepsAdmin {
		s.admin = admin
	}
	return err
}
func (s *stand) Exists(_ context.Context, a string) (bool, error) { return s.deployed[a], nil }
func (s *stand) Uploaded(context.Context, [32]byte) (bool, error) { return s.uploaded, nil }
func (s *stand) Upload(context.Context, []byte) error {
	err := s.run(UploadCode)
	s.uploaded = s.uploaded || err == nil
	return err
}
func (s *stand) RulesAddress([32]byte, contract.Config) (string, error) { return rules, nil }
func (s *stand) Deploy(_ context.Context, _ [32]byte, c contract.Config) error {
	err := s.run(CreateRules)
	if err == nil {
		s.deployed[rules], s.config = true, c
	}
	return err
}
func (s *stand) Config(context.Context, string) (contract.Config, error) {
	c := s.config
	c.Officers = slices.Clone(c.Officers)
	if s.spoil != nil {
		s.spoil(&c)
	}
	return c, nil
}

func address() string { return keypair.MustRandom().Address() }

// fresh is a chain where only the accounts exist, and a request that fits it.
func fresh() (*stand, Request) {
	s := &stand{issuer: address(), accounts: map[string]account.State{}, deployed: map[string]bool{}}
	req := Request{
		Code: "FAIR", Officers: []string{address(), address()}, Reviewer: address(),
		EmergencyWindow: 72 * time.Hour, Cooldown: 7 * 24 * time.Hour, AnswerTime: 120 * time.Hour,
		Wasm: []byte("\x00asm\x01"),
	}
	for _, a := range append([]string{s.issuer, req.Reviewer}, req.Officers...) {
		s.accounts[a] = account.State{Exists: true}
	}
	return s, req
}

var all = []Step{AllowFreezing, CreateToken, UploadCode, CreateRules, HandOver}

func apply(s *stand, req Request) ([]Step, error) {
	plan, err := Look(ctx, s, req)
	if err != nil {
		return nil, err
	}
	var done []Step
	err = Apply(ctx, s, plan, func(step Step) { done = append(done, step) })
	return done, err
}

func TestLookChangesNothing(t *testing.T) {
	s, req := fresh()
	plan, err := Look(ctx, s, req)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plan.Steps, all) || len(s.done) != 0 {
		t.Errorf("to do %v, done %v", plan.Steps, s.done)
	}
	want := contract.Config{Token: token, Officers: slices.Sorted(slices.Values(req.Officers)), Reviewer: req.Reviewer,
		EmergencyWindow: 259200, Cooldown: 604800, AnswerTime: 432000}
	got := plan.Config
	if got.Token != want.Token || got.EmergencyWindow != want.EmergencyWindow || got.Cooldown != want.Cooldown ||
		got.AnswerTime != want.AnswerTime || !slices.Equal(got.Officers, want.Officers) || got.Reviewer != want.Reviewer {
		t.Errorf("setup %+v", got)
	}
}

func TestApplyDoesEveryStepInOrderThenNothing(t *testing.T) {
	s, req := fresh()
	done, err := apply(s, req)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(done, all) || !slices.Equal(s.done, all) || s.admin != rules {
		t.Errorf("done %v, admin %s", done, s.admin)
	}
	again, err := apply(s, req)
	if err != nil || len(again) != 0 || len(s.done) != len(all) {
		t.Errorf("a second run did %v, %v", again, err)
	}
}

// A dropped connection stops a setup halfway. Running it again must finish it and repeat nothing.
func TestAFailedSetupCarriesOn(t *testing.T) {
	for i, step := range all {
		s, req := fresh()
		s.fails = step
		done, err := apply(s, req)
		if err == nil || !strings.Contains(err.Error(), string(step)) || !slices.Equal(done, all[:i]) {
			t.Fatalf("failing at %q: did %v, %v", step, done, err)
		}
		s.fails = ""
		rest, err := apply(s, req)
		if err != nil || !slices.Equal(rest, all[i:]) {
			t.Errorf("after failing at %q: did %v, %v", step, rest, err)
		}
	}
}

func TestOfficersInAnotherOrderAreTheSameSetup(t *testing.T) {
	s, req := fresh()
	first, err := Look(ctx, s, req)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(req.Officers)
	second, err := Look(ctx, s, req)
	if err != nil || !slices.Equal(first.Config.Officers, second.Config.Officers) {
		t.Errorf("%v then %v, %v", first.Config.Officers, second.Config.Officers, err)
	}
}

// The issuer may already be able to freeze, and may use other flags. Those are its own business.
func TestAnIssuerThatCanAlreadyFreezeIsLeftAlone(t *testing.T) {
	for _, locked := range []bool{false, true} {
		s, req := fresh()
		s.accounts[s.issuer] = account.State{Exists: true, Revocable: true, Immutable: locked}
		done, err := apply(s, req)
		if err != nil || !slices.Equal(done, all[1:]) {
			t.Errorf("locked %v: did %v, %v", locked, done, err)
		}
	}
}

func TestCodeAlreadyUploadedIsNotSentAgain(t *testing.T) {
	s, req := fresh()
	s.uploaded = true
	done, err := apply(s, req)
	if err != nil || slices.Contains(done, UploadCode) {
		t.Errorf("did %v, %v", done, err)
	}
}

func TestTheTokenIsNotHandedToAContractThatReadsWrong(t *testing.T) {
	for name, spoil := range map[string]func(*contract.Config){
		"token":    func(c *contract.Config) { c.Token = "OTHER" },
		"officers": func(c *contract.Config) { c.Officers[1] = "SOMEONE" },
		"reviewer": func(c *contract.Config) { c.Reviewer = "SOMEONE" },
		"window":   func(c *contract.Config) { c.EmergencyWindow++ },
		"cooldown": func(c *contract.Config) { c.Cooldown++ },
		"answer":   func(c *contract.Config) { c.AnswerTime++ },
	} {
		s, req := fresh()
		s.spoil = spoil
		done, err := apply(s, req)
		if err == nil || slices.Contains(done, HandOver) || slices.Contains(s.done, HandOver) || s.admin != s.issuer {
			t.Errorf("wrong %s: did %v, admin %s, %v", name, done, s.admin, err)
		}
	}
}

func TestAHandOverThatDidNotHappenIsAnError(t *testing.T) {
	s, req := fresh()
	s.keepsAdmin = true
	if _, err := apply(s, req); err == nil || !strings.Contains(err.Error(), "not by the rules contract") {
		t.Errorf("got %v", err)
	}
}

func TestMistakesAreRefused(t *testing.T) {
	stranger := address()
	for _, tt := range []struct {
		name  string
		spoil func(*stand, *Request)
		want  string
	}{
		{"a code too long", func(_ *stand, r *Request) { r.Code = "ABCDEFGHIJKLM" }, "asset code"},
		{"a code with a space", func(_ *stand, r *Request) { r.Code = "FA IR" }, "asset code"},
		{"one officer", func(_ *stand, r *Request) { r.Officers = r.Officers[:1] }, "two officers"},
		{"the same officer twice", func(_ *stand, r *Request) { r.Officers[1] = r.Officers[0] }, "twice"},
		{"a bad officer address", func(_ *stand, r *Request) { r.Officers[1] = "GABC" }, "not an account address"},
		{"a bad reviewer address", func(_ *stand, r *Request) { r.Reviewer = "" }, "not an account address"},
		{"a reviewer who is an officer", func(_ *stand, r *Request) { r.Reviewer = r.Officers[0] }, "also be an officer"},
		{"no time limit", func(_ *stand, r *Request) { r.Cooldown = 0 }, "cooldown"},
		{"no answer time", func(_ *stand, r *Request) { r.AnswerTime = 0 }, "answer time"},
		{"part of a second", func(_ *stand, r *Request) { r.Cooldown = 1500 * time.Millisecond }, "cooldown"},
		{"a negative time", func(_ *stand, r *Request) { r.EmergencyWindow = -time.Hour }, "emergency window"},
		{"not a contract file", func(_ *stand, r *Request) { r.Wasm = []byte("hello") }, "not a built contract"},
		{"no issuer account", func(s *stand, _ *Request) { delete(s.accounts, s.issuer) }, "issuer's account"},
		{"an officer with no account", func(_ *stand, r *Request) { r.Officers[1] = stranger }, "no account " + stranger},
		{"a reviewer with no account", func(_ *stand, r *Request) { r.Reviewer = stranger }, "no account " + stranger},
		{"flags locked", func(s *stand, _ *Request) {
			s.accounts[s.issuer] = account.State{Exists: true, Immutable: true}
		}, "immutable"},
		{"a token run by someone else", func(s *stand, _ *Request) {
			s.deployed[token], s.admin = true, "OTHER"
		}, "already run by OTHER"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, req := fresh()
			tt.spoil(s, &req)
			if _, err := apply(s, req); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if len(s.done) != 0 {
				t.Errorf("did %v", s.done)
			}
		})
	}
}

func TestTheReviewerHasToBeIndependent(t *testing.T) {
	for _, who := range []string{"an officer", "the issuer"} {
		s, req := fresh()
		key := req.Officers[1]
		if who == "the issuer" {
			key = s.issuer
		}
		s.accounts[req.Reviewer] = account.State{Exists: true, Needs: 1,
			Keys: map[string]uint32{req.Reviewer: 1, key: 1}}
		_, err := Look(ctx, s, req)
		if err == nil || !strings.Contains(err.Error(), "would not be independent") || len(s.done) != 0 {
			t.Errorf("%s can sign for the reviewer: %v", who, err)
		}
	}
}

func TestLookCountsTheReviewersKeys(t *testing.T) {
	spare := address()
	for name, tt := range map[string]struct {
		needs uint32
		want  int
	}{"either key alone": {1, 2}, "both together": {2, 0}} {
		s, req := fresh()
		s.accounts[req.Reviewer] = account.State{Exists: true, Needs: tt.needs,
			Keys: map[string]uint32{req.Reviewer: 1, spare: 1}}
		plan, err := Look(ctx, s, req)
		if err != nil || plan.ReviewerKeys != tt.want {
			t.Errorf("%s: %d keys, %v", name, plan.ReviewerKeys, err)
		}
	}
}
