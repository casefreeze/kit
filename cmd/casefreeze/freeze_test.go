package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/casefreeze/kit/casework"
	"github.com/casefreeze/kit/chain"
	"github.com/casefreeze/kit/freeze"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/casefreeze/kit/trustline"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

type bench struct {
	server              *fakerpc.Server
	officer, issuer     *keypair.Full
	open                uint32
	reason, contractArg string
	// held is the issuer's hold on the holder; nil is none.
	held *xdr.ScVal
}

// freezing is a contract with no case yet, whose holder can send, and every key in the environment.
func freezing(t *testing.T) *bench {
	s := &bench{server: fakerpc.New(t), officer: keypair.MustRandom(), issuer: keypair.MustRandom()}
	s.server.Lines[fakerpc.Holder] = 1
	s.server.Accounts[s.officer.Address()] = true
	s.server.Accounts[s.issuer.Address()] = true
	s.server.Call = func(_, function string, _ []xdr.ScVal) (xdr.ScVal, string) {
		switch function {
		case "held":
			if s.held != nil {
				return *s.held, ""
			}
			return fakerpc.Void(), ""
		case "open_cases":
			return fakerpc.U32(s.open), ""
		case "config":
			return fakerpc.Struct(fakerpc.Config()), ""
		case "name":
			return fakerpc.Text("FAIR:" + s.issuer.Address()), ""
		}
		return fakerpc.U64(1), ""
	}
	s.server.OnSend = func(op xdr.Operation) {
		if op.Body.Type == xdr.OperationTypeSetTrustLineFlags {
			s.server.Lines[fakerpc.Holder] = 0
			return
		}
		if op.Body.Type == xdr.OperationTypePayment {
			s.server.Balances[fakerpc.Holder] += int64(op.Body.MustPaymentOp().Amount)
			return
		}
		s.open, s.server.Lines[fakerpc.Holder] = 1, 2
	}
	s.reason = filepath.Join(t.TempDir(), "reason.txt")
	if err := os.WriteFile(s.reason, []byte("why"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(officerKey, s.officer.Seed())
	t.Setenv(secondKey, "")
	t.Setenv(issuerKey, s.issuer.Seed())
	return s
}

func (s *bench) run(command string, more ...string) (int, string, string) {
	args := []string{command, "--contract", fakerpc.Rules, "--rpc", s.server.URL, "--holder", fakerpc.Holder}
	return casefreeze(append(args, more...)...)
}

func TestFreezeCompletes(t *testing.T) {
	s := freezing(t)
	code, out, errs := s.run("freeze", "--reason", s.reason)
	if code != exitComplete || errs != "" {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	for _, want := range []string{"case 1 is open", "reason  ", "frozen completely"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if len(s.server.Sent) != 2 {
		t.Errorf("%d transactions, want the freeze and the revoke", len(s.server.Sent))
	}
}

func TestFreezeWithoutTheIssuerKeySaysHowToFinishAndRevokeFinishes(t *testing.T) {
	s := freezing(t)
	t.Setenv(issuerKey, "")
	code, out, errs := s.run("freeze", "--reason", s.reason)
	if code != exitIncomplete || errs != "" || !strings.Contains(out, "NOT complete") ||
		!strings.Contains(out, "casefreeze revoke --contract "+fakerpc.Rules+" --holder "+fakerpc.Holder) {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}

	if code, _, errs := s.run("revoke"); code != exitFailed || !strings.Contains(errs, issuerKey) {
		t.Errorf("revoke without the key: exit %d, %s", code, errs)
	}
	t.Setenv(issuerKey, s.issuer.Seed())
	if code, out, errs := s.run("revoke"); code != exitComplete || !strings.Contains(out, "frozen completely") {
		t.Errorf("exit %d\n%s%s", code, out, errs)
	}
	if code, out, _ := s.run("revoke"); code != exitComplete || !strings.Contains(out, "nothing was sent") {
		t.Errorf("twice: exit %d\n%s", code, out)
	}
}

func TestFreezeTwiceIsRefused(t *testing.T) {
	s := freezing(t)
	s.open = 1
	code, _, errs := s.run("freeze", "--reason", s.reason)
	if code != exitFailed || !strings.Contains(errs, "--another") || len(s.server.Sent) != 0 {
		t.Errorf("exit %d, %d sent\n%s", code, len(s.server.Sent), errs)
	}
}

func TestFreezeMistakesSendNothingAndNeverShowAKey(t *testing.T) {
	stranger := keypair.MustRandom()
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// A secret key with its last letter changed, as from a bad paste.
	broken := stranger.Seed()[:55] + "1"

	for _, tt := range []struct {
		name string
		env  map[string]string
		more []string
		want string
	}{
		{"no officer key", map[string]string{officerKey: ""}, nil, officerKey},
		{"a broken officer key", map[string]string{officerKey: broken}, nil, "does not hold a secret key"},
		{"the wrong issuer key", map[string]string{issuerKey: stranger.Seed()}, nil, "is not the issuer"},
		{"an order and one officer", nil, []string{"--order", "REASON"}, secondKey},
		{"an empty document", nil, []string{"--reason", empty}, "is empty"},
		{"a missing document", nil, []string{"--reason", empty + ".none"}, "empty.none"},
		{"no reason", nil, []string{"--reason", ""}, "usage"},
		{"court without an order", nil, []string{"--court"}, "needs the order"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := freezing(t)
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			more := append([]string{"--reason", s.reason}, tt.more...)
			for i, arg := range more {
				if arg == "REASON" {
					more[i] = s.reason
				}
			}
			code, out, errs := s.run("freeze", more...)
			if code != exitFailed || !strings.Contains(errs, tt.want) {
				t.Errorf("exit %d, want %q in\n%s%s", code, tt.want, out, errs)
			}
			if len(s.server.Sent) != 0 {
				t.Error("something was sent")
			}
			for _, secret := range []string{s.officer.Seed(), s.issuer.Seed(), stranger.Seed(), broken} {
				if strings.Contains(out+errs, secret[:20]) {
					t.Error("a secret key was printed")
				}
			}
		})
	}
}

// A contract has no trustline and no offers: the freeze is complete without the issuer's second step.
func TestFreezeAndReleaseAContract(t *testing.T) {
	s := freezing(t)
	vault := fakerpc.Token
	authorized := true
	base := s.server.Call
	s.server.Call = func(id, function string, args []xdr.ScVal) (xdr.ScVal, string) {
		if function == "authorized" {
			return xdr.ScVal{Type: xdr.ScValTypeScvBool, B: &authorized}, ""
		}
		return base(id, function, args)
	}
	s.server.OnSend = func(xdr.Operation) { s.open, authorized = 1, false }

	code, out, errs := casefreeze("freeze", "--contract", fakerpc.Rules, "--rpc", s.server.URL,
		"--holder", vault, "--reason", s.reason)
	says(t, code, out, errs, exitComplete, "case 1 is open", "the contract can neither send nor receive")
	if len(s.server.Sent) != 1 || strings.Contains(out, "offers") {
		t.Errorf("%d transactions\n%s", len(s.server.Sent), out)
	}

	var released, problems strings.Builder
	code = standing(&released, &problems, fakerpc.Rules, casework.Target{Case: 1, Holder: vault},
		casework.After{Closed: true, State: trustline.Authorized}, nil)
	says(t, code, released.String(), problems.String(), exitComplete, "the contract can send and receive again")
}

// After confirm, release or decide, a revoked line that holds nothing is not a finished freeze.
func TestACaseWithAnEmptyLineIsNotSaidToBeFrozen(t *testing.T) {
	target := casework.Target{Case: 1, Holder: fakerpc.Holder}
	for _, after := range []casework.After{
		{State: trustline.Revoked, Deletable: true},
		{Closed: true, Open: 1, State: trustline.Revoked, Deletable: true},
	} {
		var out, problems strings.Builder
		code := standing(&out, &problems, fakerpc.Rules, target, after, nil)
		says(t, code, out.String(), problems.String(), exitIncomplete, "the holder can delete it", "casefreeze revoke")
	}
}

// Offers and pooled tokens are only said to be exposed when that is known.
func TestARevokeThatMayHaveGoneThroughIsNotSaidToBeMissing(t *testing.T) {
	for _, err := range []error{freeze.ErrUnread, chain.ErrUnconfirmed} {
		var out, problems strings.Builder
		code := report(&out, &problems, fakerpc.Rules, freeze.Request{Holder: fakerpc.Holder},
			freeze.Result{Case: 1, State: trustline.Limited}, err)
		says(t, code, out.String(), problems.String(), exitIncomplete, "NOT confirmed", "casefreeze revoke")
		if strings.Contains(out.String(), "can still be taken") {
			t.Errorf("%v: said as if it were known\n%s", err, out.String())
		}
	}
}

// The revoke went through here, so this is something left to do and not a failure.
func TestRevokeThatLeavesTheLineEmptyIsNotAFailure(t *testing.T) {
	s := freezing(t)
	s.open, s.server.Lines[fakerpc.Holder] = 1, 2
	s.server.OnSend = func(op xdr.Operation) {
		if op.Body.Type == xdr.OperationTypeSetTrustLineFlags {
			s.server.Lines[fakerpc.Holder] = 0
		}
	}
	code, out, errs := s.run("revoke")
	says(t, code, out, errs, exitIncomplete, "can delete it")
}
