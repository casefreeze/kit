package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// live is a contract with one open case, number 3, whose reason is the file in setup. The fields of
// the case can be changed by a test, and after says what a call does to them.
type live struct {
	*bench
	second, reviewer *keypair.Full
	fields           map[string]xdr.ScVal
	after            func()
	order, decision  string
}

func liveCase(t *testing.T) *live {
	l := &live{bench: freezing(t), second: keypair.MustRandom(), reviewer: keypair.MustRandom()}
	l.server.Accounts[l.second.Address()] = true
	l.server.Accounts[l.reviewer.Address()] = true
	l.server.Lines[fakerpc.Holder], l.server.Balances[fakerpc.Holder] = 0, 100
	l.open = 1

	reason, err := fingerprintOf(l.reason)
	if err != nil {
		t.Fatal(err)
	}
	raw := xdr.ScBytes(reason[:])
	l.fields = fakerpc.Case(fakerpc.Holder)
	l.fields["reason"] = xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &raw}

	setupCall := l.server.Call
	l.server.Call = func(id, function string, args []xdr.ScVal) (xdr.ScVal, string) {
		switch function {
		case "case":
			return fakerpc.Struct(l.fields), ""
		case "config":
			config := fakerpc.Config()
			config["reviewer"] = fakerpc.Address(l.reviewer.Address())
			return fakerpc.Struct(config), ""
		case "confirm", "release", "decide":
			return fakerpc.Void(), ""
		}
		return setupCall(id, function, args)
	}
	l.server.Result = fakerpc.Void()
	l.server.OnSend = func(xdr.Operation) {
		if l.after != nil {
			l.after()
		}
	}

	dir := t.TempDir()
	l.order, l.decision = filepath.Join(dir, "order.txt"), filepath.Join(dir, "decision.txt")
	for path, text := range map[string]string{l.order: "the order", l.decision: "the answer"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keys(t, l.officer, l.second, nil)
	t.Setenv(reviewerKey, l.reviewer.Seed())
	return l
}

// closes makes the next call close the case and leave the holder as given.
func (l *live) closes(open uint32, flags uint32) {
	l.after = func() {
		l.fields["ending"] = fakerpc.U32(3)
		l.open = open
		l.server.Lines[fakerpc.Holder] = flags
	}
}

func (l *live) on(command string, more ...string) (int, string, string) {
	return l.run(command, append([]string{"--case", "3"}, more...)...)
}

// sent is the arguments of the one call that was sent.
func (l *live) sent(t *testing.T, function string) []xdr.ScVal {
	t.Helper()
	if len(l.server.Sent) != 1 {
		t.Fatalf("%d transactions sent", len(l.server.Sent))
	}
	call := l.server.Sent[0].Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
	if string(call.FunctionName) != function {
		t.Fatalf("sent %s", call.FunctionName)
	}
	return call.Args
}

func says(t *testing.T, code int, out, errs string, wantCode int, want ...string) {
	t.Helper()
	if code != wantCode {
		t.Errorf("exit %d, want %d\n%s%s", code, wantCode, out, errs)
	}
	for _, text := range want {
		if !strings.Contains(out+errs, text) {
			t.Errorf("no %q in\n%s%s", text, out, errs)
		}
	}
}

func TestConfirm(t *testing.T) {
	l := liveCase(t)
	code, out, errs := l.on("confirm", "--reason", l.reason, "--order", l.order, "--court")
	says(t, code, out, errs, exitComplete, "no longer runs out", "case 3 is open", "the holder stays frozen")
	args := l.sent(t, "confirm")
	order, _ := fingerprintOf(l.order)
	if got := args[2].MustBytes(); string(got) != string(order[:]) || !args[3].MustB() || uint64(args[1].MustU64()) != 3 {
		t.Errorf("sent %v", args)
	}
}

func TestConfirmSaysWhenTheSecondStepIsMissing(t *testing.T) {
	l := liveCase(t)
	l.server.Lines[fakerpc.Holder] = 2
	code, out, errs := l.on("confirm", "--reason", l.reason, "--order", l.order)
	says(t, code, out, errs, exitIncomplete, "NOT complete", "casefreeze revoke")
	l.server.Lines[fakerpc.Holder] = 1
	l.server.Sent = nil
	code, out, errs = l.on("confirm", "--reason", l.reason, "--order", l.order)
	says(t, code, out, errs, exitIncomplete, "NOT frozen")
	delete(l.server.Lines, fakerpc.Holder)
	l.server.Sent = nil
	code, out, errs = l.on("confirm", "--reason", l.reason, "--order", l.order)
	says(t, code, out, errs, exitIncomplete, "NOT complete", "deleted the trustline")
}

func TestRelease(t *testing.T) {
	for _, tt := range []struct {
		name  string
		open  uint32
		flags uint32
		code  int
		want  string
	}{
		{"the only case", 0, 1, exitComplete, "the issuer has to stop it again"},
		{"another case is open", 1, 0, exitComplete, "stays frozen: 1 other"},
		{"still unable to send", 0, 2, exitIncomplete, "NOT unfrozen"},
		// Closing one case says nothing about whether the others still hold.
		{"another case is open, but the holder can send", 1, 1, exitIncomplete, "NOT frozen"},
		{"another case is open, and offers are still out", 1, 2, exitIncomplete, "NOT complete"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := liveCase(t)
			l.closes(tt.open, tt.flags)
			code, out, errs := l.on("release")
			says(t, code, out, errs, tt.code, "case 3 is closed", tt.want)
			l.sent(t, "release")
		})
	}
}

// Another open case does not keep a holder frozen who has deleted the trustline.
func TestReleaseSaysADeletedTrustlineIsNotFrozen(t *testing.T) {
	l := liveCase(t)
	l.closes(1, 0)
	closes := l.after
	l.after = func() { closes(); delete(l.server.Lines, fakerpc.Holder) }
	code, out, errs := l.on("release")
	says(t, code, out, errs, exitIncomplete, "case 3 is closed", "deleted the trustline")
}

func TestDecide(t *testing.T) {
	for _, tt := range []struct {
		name, flag string
		closes     bool
		upheld     bool
		want       string
	}{
		{"upheld", "--uphold", false, true, "the holder stays frozen"},
		{"rejected", "--reject", true, false, "can send again"},
		{"rejected under a court order", "--reject", false, false, "from a court"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := liveCase(t)
			if tt.closes {
				l.closes(0, 1)
			}
			code, out, errs := l.on("decide", "--decision", l.decision, tt.flag)
			says(t, code, out, errs, exitComplete, "the answer is recorded", tt.want)
			if got := l.sent(t, "decide")[1].MustB(); got != tt.upheld {
				t.Errorf("sent upheld %v", got)
			}
		})
	}
}

func TestCaseMistakesSendNothing(t *testing.T) {
	stranger := keypair.MustRandom()
	for _, tt := range []struct {
		name string
		run  func(t *testing.T, l *live) (int, string, string)
		want string
	}{
		{"another holder", func(t *testing.T, l *live) (int, string, string) {
			l.fields["holder"] = fakerpc.Address(fakerpc.Reviewer)
			return l.on("release")
		}, "another holder"},
		{"a closed case", func(t *testing.T, l *live) (int, string, string) {
			l.fields["ending"] = fakerpc.U32(1)
			return l.on("release")
		}, "already closed"},
		{"another reason document", func(t *testing.T, l *live) (int, string, string) {
			return l.on("confirm", "--reason", l.order, "--order", l.order)
		}, "not the reason document"},
		{"release with one officer", func(t *testing.T, l *live) (int, string, string) {
			t.Setenv(secondKey, "")
			return l.on("release")
		}, secondKey},
		{"release with one officer twice", func(t *testing.T, l *live) (int, string, string) {
			t.Setenv(secondKey, l.officer.Seed())
			return l.on("release")
		}, "second, different officer"},
		{"decide with another key", func(t *testing.T, l *live) (int, string, string) {
			t.Setenv(reviewerKey, stranger.Seed())
			return l.on("decide", "--decision", l.decision, "--uphold")
		}, "only the reviewer"},
		{"decide without saying which way", func(t *testing.T, l *live) (int, string, string) {
			return l.on("decide", "--decision", l.decision)
		}, "usage"},
		{"decide both ways", func(t *testing.T, l *live) (int, string, string) {
			return l.on("decide", "--decision", l.decision, "--uphold", "--reject")
		}, "usage"},
		{"no case number", func(t *testing.T, l *live) (int, string, string) { return l.run("release") }, "usage"},
		{"confirm without the order", func(t *testing.T, l *live) (int, string, string) {
			return l.on("confirm", "--reason", l.reason)
		}, "usage"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := liveCase(t)
			code, out, errs := tt.run(t, l)
			says(t, code, out, errs, exitFailed, tt.want)
			if len(l.server.Sent) != 0 {
				t.Error("something was sent")
			}
			for _, key := range []*keypair.Full{l.officer, l.second, l.reviewer, stranger} {
				if strings.Contains(out+errs, key.Seed()[:20]) {
					t.Error("a secret key was printed")
				}
			}
		})
	}
}

func TestReleaseByTwoOfficersOnTwoComputers(t *testing.T) {
	l := liveCase(t)
	l.closes(0, 1)
	request := filepath.Join(t.TempDir(), "request.txt")
	command := func(args ...string) (int, string, string) {
		return casefreeze(append(args, "--contract", fakerpc.Rules, "--rpc", l.server.URL)...)
	}

	keys(t, nil, nil, nil)
	prepare := []string{"prepare-release", "--officer", l.officer.Address(), "--second", l.second.Address(),
		"--case", "3", "--out", request}
	code, out, errs := command(append(prepare, "--holder", fakerpc.Reviewer)...)
	says(t, code, out, errs, exitFailed, "another holder")
	code, out, errs = command(append(prepare, "--holder", fakerpc.Holder)...)
	says(t, code, out, errs, exitComplete, "release case       3", fakerpc.Holder, "Nothing is released yet")

	keys(t, nil, l.second, nil)
	approve := []string{"approve", "--request", request, "--sign"}
	code, out, errs = command(approve...)
	says(t, code, out, errs, exitFailed, "a release, --holder")
	code, out, errs = command(append(approve, "--holder", fakerpc.Reviewer)...)
	says(t, code, out, errs, exitFailed, "nothing was signed")
	code, out, errs = command(append(approve, "--holder", fakerpc.Holder)...)
	says(t, code, out, errs, exitComplete, "about the holder you named", "Signed")

	keys(t, l.officer, nil, nil)
	code, out, errs = command("submit", "--request", request)
	says(t, code, out, errs, exitComplete, "case 3 is closed", "can send again", "the issuer has to stop it again")
	l.sent(t, "release")
}

func TestDecideWithASpareKey(t *testing.T) {
	l := liveCase(t)
	spare := keypair.MustRandom()
	l.server.Keys[l.reviewer.Address()] = fakerpc.AccountKeys{Others: map[string]uint32{spare.Address(): 1}}
	// The first key no longer counts for the account.
	code, out, errs := l.on("decide", "--decision", l.decision, "--uphold")
	says(t, code, out, errs, exitFailed, "does not sign for")
	t.Setenv(reviewerKey, spare.Seed())
	code, out, errs = l.on("decide", "--decision", l.decision, "--uphold")
	says(t, code, out, errs, exitComplete, "the answer is recorded")
	if len(l.server.Sent) != 1 || strings.Contains(out+errs, spare.Seed()[:20]) {
		t.Errorf("%d sent\n%s", len(l.server.Sent), out)
	}
}
