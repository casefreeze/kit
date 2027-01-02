package main

import (
	"strings"
	"testing"

	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// holdUntil is a hold as the contract returns it.
func holdUntil(until uint64) *xdr.ScVal {
	v := fakerpc.Struct(map[string]xdr.ScVal{"reason": fakerpc.Hash(5), "until": fakerpc.U64(until)})
	return &v
}

func TestHoldIsSignedByTheIssuerAndSaysHowLongItLasts(t *testing.T) {
	s := freezing(t)
	s.server.Result = fakerpc.Void()
	code, out, errs := s.run("hold", "--reason", s.reason)
	says(t, code, out, errs, exitComplete, "the hold is recorded", "stay stopped for 1m30s", "open a case")

	if len(s.server.Sent) != 1 {
		t.Fatalf("%d transactions sent", len(s.server.Sent))
	}
	call := s.server.Sent[0].Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
	issuer := call.Args[0].MustAddress()
	if string(call.FunctionName) != "hold" || issuer.MustAccountId().Address() != s.issuer.Address() {
		t.Errorf("sent %s by %v", call.FunctionName, issuer)
	}
	reason, _ := fingerprintOf(s.reason)
	if got := call.Args[2].MustBytes(); string(got) != string(reason[:]) {
		t.Errorf("sent another reason: %x", got)
	}
}

func TestHoldTheContractRefusesSendsNothing(t *testing.T) {
	s := freezing(t)
	answer := s.server.Call
	s.server.Call = func(id, function string, args []xdr.ScVal) (xdr.ScVal, string) {
		if function == "hold" {
			return xdr.ScVal{}, "HostError: Error(Contract, #26)"
		}
		return answer(id, function, args)
	}
	code, out, errs := s.run("hold", "--reason", s.reason)
	says(t, code, out, errs, exitFailed, "needs no hold")
	if len(s.server.Sent) != 0 {
		t.Errorf("%d transactions sent", len(s.server.Sent))
	}
}

// Closing the last case under a hold must not say the holder can send.
func TestReleaseUnderAHold(t *testing.T) {
	for _, tt := range []struct {
		name  string
		flags uint32
		code  int
		want  string
	}{
		{"still stopped", 0, exitComplete, "the holder stays stopped: the issuer has a hold until 1 January 1970 at 00:09:50 UTC"},
		{"the issuer let them go itself", 1, exitIncomplete, "NOT stopped"},
		{"offers still out", 2, exitIncomplete, "NOT complete"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := liveCase(t)
			l.closes(0, tt.flags)
			closes := l.after
			l.after = func() { closes(); l.held = holdUntil(590) }
			code, out, errs := l.on("release")
			says(t, code, out, errs, tt.code, "case 3 is closed", tt.want)
			if strings.Contains(out, "can send again") {
				t.Errorf("says the holder can send again:\n%s", out)
			}
		})
	}
}

func TestReleaseHeld(t *testing.T) {
	for _, tt := range []struct {
		name string
		hold *xdr.ScVal
		open uint32
		code int
		want string
		sent int
	}{
		{"over", holdUntil(500), 0, exitComplete, "the holder can send again", 1},
		{"still running", holdUntil(600), 0, exitFailed, "it runs until 1 January 1970 at 00:10:00 UTC", 0},
		{"a case is open", holdUntil(0), 1, exitFailed, "while a case is open", 0},
		{"no hold", nil, 0, exitFailed, "has no hold", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := freezing(t)
			s.held, s.open, s.server.Lines[fakerpc.Holder] = tt.hold, tt.open, 0
			s.server.Result = fakerpc.Void()
			s.server.OnSend = func(xdr.Operation) { s.server.Lines[fakerpc.Holder] = 1 }
			anyone := keypair.MustRandom()
			s.server.Accounts[anyone.Address()] = true
			t.Setenv(holderKey, anyone.Seed())

			code, out, errs := s.run("release-held")
			says(t, code, out, errs, tt.code, tt.want)
			if len(s.server.Sent) != tt.sent {
				t.Errorf("%d transactions sent, want %d", len(s.server.Sent), tt.sent)
			}
		})
	}
}

func TestStatusSaysTheIssuerHasAHold(t *testing.T) {
	for _, tt := range []struct {
		name  string
		open  uint32
		until uint64
		want  []string
	}{
		{"running", 0, 600, []string{"FROZEN: no case is open, but the issuer has a hold", "It runs until"}},
		{"over", 0, 500, []string{"The hold is over", "casefreeze release-held --contract"}},
		{"beside a case", 1, 0, []string{"case 2", "After the last case closes the account stays stopped for 1m30s"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := frozenHolder(t)
			f.open, f.held = tt.open, holdUntil(tt.until)
			code, out, errs := f.run("status", "--holder", f.holder.Address())
			says(t, code, out, errs, exitAttention, tt.want...)
			if strings.Contains(out, "no case says why") {
				t.Errorf("says nothing explains it:\n%s", out)
			}
		})
	}
}

// A hold that is over holds somebody until it is lifted, so watch has to say so.
func TestWatchSaysAHoldIsOver(t *testing.T) {
	f := frozenHolder(t)
	f.open, f.held = 0, holdUntil(500)
	answer := f.server.Call
	f.server.Call = func(id, function string, args []xdr.ScVal) (xdr.ScVal, string) {
		if function == "case" {
			fields := fakerpc.Case(f.holder.Address())
			fields["ending"] = fakerpc.U32(3)
			return fakerpc.Struct(fields), ""
		}
		return answer(id, function, args)
	}
	code, out, errs := casefreeze("watch", "--contract", fakerpc.Rules, "--rpc", f.server.URL)
	says(t, code, out, errs, exitAttention, "needing attention: 1", "hold over", "casefreeze release-held")
}
