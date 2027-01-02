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

// frozen is a contract whose second case is open and about a holder who has their key. The ledger's
// time is 500 and the reviewer has 90 seconds to answer.
type frozen struct {
	server *fakerpc.Server
	holder *keypair.Full
	fields map[string]xdr.ScVal
	open   uint32
	appeal string
	// held is the issuer's hold on the holder; nil is none.
	held *xdr.ScVal
}

func frozenHolder(t *testing.T) *frozen {
	f := &frozen{server: fakerpc.New(t), holder: keypair.MustRandom(), open: 1}
	f.fields = fakerpc.Case(f.holder.Address())
	f.server.Accounts[f.holder.Address()] = true
	f.server.Lines[f.holder.Address()] = 0
	f.server.Result = fakerpc.Void()
	f.server.Approvals = func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
		if call.FunctionName == "appeal" {
			return []xdr.SorobanAuthorizationEntry{fakerpc.BySender(call)}
		}
		return nil // nobody has to approve a late release
	}
	f.server.Call = func(_, function string, args []xdr.ScVal) (xdr.ScVal, string) {
		switch function {
		case "held":
			if f.held != nil {
				return *f.held, ""
			}
			return fakerpc.Void(), ""
		case "case_count":
			return fakerpc.U64(2), ""
		case "case":
			if args[0].MustU64() == 1 {
				return fakerpc.Struct(fakerpc.Case(fakerpc.Vault)), ""
			}
			return fakerpc.Struct(f.fields), ""
		case "open_cases":
			return fakerpc.U32(f.open), ""
		case "config":
			return fakerpc.Struct(fakerpc.Config()), ""
		case "name":
			return fakerpc.Text("FAIR:" + fakerpc.Issuer), ""
		case "authorized":
			return fakerpc.Bool(false), ""
		case "appeal", "release_expired", "release_unanswered":
			return fakerpc.Void(), ""
		}
		return xdr.ScVal{}, "HostError: no such function " + function
	}
	f.appeal = filepath.Join(t.TempDir(), "appeal.txt")
	if err := os.WriteFile(f.appeal, []byte("this is wrong"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(holderKey, f.holder.Seed())
	return f
}

func (f *frozen) run(command string, more ...string) (int, string, string) {
	return casefreeze(append([]string{command, "--contract", fakerpc.Rules, "--rpc", f.server.URL}, more...)...)
}

// emergency makes the case one without an order, which runs out at the given time.
func (f *frozen) emergency(ends uint64) {
	f.fields["order"], f.fields["ordered_at"], f.fields["expires_at"] = fakerpc.Void(), fakerpc.U64(0), fakerpc.U64(ends)
}

func (f *frozen) appealed(at uint64) {
	f.fields["appeal"], f.fields["appealed_at"] = fakerpc.Hash(3), fakerpc.U64(at)
}

func TestStatusSaysWhatTheHolderCanDo(t *testing.T) {
	const canAppeal, canRelease = "casefreeze appeal --contract", "casefreeze release-late --contract"
	for _, tt := range []struct {
		name   string
		change func(*frozen)
		want   []string
		not    []string
	}{
		{"an order and no appeal", func(*frozen) {},
			[]string{"FROZEN", "token     FAIR", "case 2, opened 1 January 1970", "can appeal, once"},
			[]string{canRelease, "sent before there is an order", "Offers they made", "case 1"}},
		{"no order yet", func(f *frozen) { f.emergency(600) },
			[]string{"order     none yet", "If no order comes by 1 January 1970 at 00:10:00 UTC", canAppeal, "sent before there is an order"},
			[]string{canRelease}},
		{"no order in time", func(f *frozen) { f.emergency(500) }, []string{canRelease}, []string{canAppeal}},
		{"the reviewer has time", func(f *frozen) { f.appealed(420) },
			[]string{"no answer yet", "The reviewer has until 1 January 1970 at 00:08:30 UTC"}, []string{canAppeal, canRelease}},
		{"the reviewer is late", func(f *frozen) { f.appealed(410) }, []string{canRelease}, []string{canAppeal}},
		{"the reviewer refused", func(f *frozen) { f.appealed(410); f.fields["decision"] = fakerpc.Hash(4) },
			[]string{"answer    0404", "Only two officers can release the holder now"}, []string{canAppeal, canRelease}},
		{"a court order", func(f *frozen) { f.fields["court"] = fakerpc.Bool(true); f.appealed(1) },
			[]string{"from a court", "Only two officers"}, []string{canRelease}},
		{"half a freeze", func(f *frozen) { f.server.Lines[f.holder.Address()] = 2 },
			[]string{"FROZEN", "Offers they made earlier can still be taken"}, nil},
		{"a case is open and the holder can send", func(f *frozen) { f.server.Lines[f.holder.Address()] = 1 },
			[]string{"NOT frozen, although a case is open", "trustline is authorized"}, []string{"went around"}},
		{"no trustline any more", func(f *frozen) { delete(f.server.Lines, f.holder.Address()) },
			[]string{"A case is open, and the holder has no trustline"}, nil},
		{"frozen without a case", func(f *frozen) { f.open = 0 },
			[]string{"no case says why"}, []string{"case 2", canAppeal}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := frozenHolder(t)
			tt.change(f)
			code, out, errs := f.run("status", "--holder", f.holder.Address())
			says(t, code, out, errs, exitAttention, tt.want...)
			for _, text := range tt.not {
				if strings.Contains(out, text) {
					t.Errorf("says %q in\n%s", text, out)
				}
			}
		})
	}
}

func TestStatusOfSomeoneWhoIsNotFrozen(t *testing.T) {
	f := frozenHolder(t)
	f.open, f.server.Lines[f.holder.Address()] = 0, 1
	code, out, errs := f.run("status", "--holder", f.holder.Address())
	says(t, code, out, errs, exitQuiet, "Not frozen")
}

func TestStatusOfAContractDoesNotOfferTheAppealCommand(t *testing.T) {
	f := frozenHolder(t)
	f.fields["holder"] = fakerpc.Address(fakerpc.Token)
	code, out, errs := f.run("status", "--holder", fakerpc.Token)
	says(t, code, out, errs, exitAttention, "FROZEN", "the way that contract signs")
	if strings.Contains(out, "casefreeze appeal") {
		t.Errorf("offers a command that cannot work:\n%s", out)
	}
}

func TestStatusNeverSaysNotFrozenWhenItCouldNotLook(t *testing.T) {
	f := frozenHolder(t)
	holder := f.holder.Address()
	for _, args := range [][]string{
		{"--contract", fakerpc.Rules, "--rpc", "http://127.0.0.1:1", "--holder", holder},
		{"--asset", "FAIR:" + fakerpc.Issuer, "--rpc", "http://127.0.0.1:1", "--holder", holder},
		// The stand-in server has no asset contract for this token.
		{"--asset", "FAIR:" + fakerpc.Issuer, "--rpc", f.server.URL, "--holder", holder},
		{"--contract", fakerpc.Rules, "--rpc", f.server.URL, "--holder", "GABC"},
	} {
		code, out, errs := casefreeze(append([]string{"status"}, args...)...)
		says(t, code, out, errs, exitFailed, "could not check")
		if out != "" {
			t.Errorf("said %s", out)
		}
	}
	for _, args := range [][]string{nil, {"--holder", holder, "--asset", "FAIR:" + fakerpc.Issuer}, {"--holder", holder, "extra"}} {
		code, out, errs := f.run("status", args...)
		says(t, code, out, errs, exitFailed, "usage")
	}
}

func TestAppealCommand(t *testing.T) {
	f := frozenHolder(t)
	code, out, errs := f.run("appeal", "--case", "2", "--appeal", f.appeal)
	says(t, code, out, errs, exitComplete, "the appeal is on case 2", "Send the document itself", "casefreeze status --contract")
	if len(f.server.Sent) != 1 {
		t.Fatalf("%d sent", len(f.server.Sent))
	}
	call := f.server.Sent[0].Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
	want, _ := fingerprintOf(f.appeal)
	if call.FunctionName != "appeal" || string(call.Args[1].MustBytes()) != string(want[:]) {
		t.Errorf("sent %s %v", call.FunctionName, call.Args)
	}
}

func TestReleaseLateCommand(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*frozen)
		want   string
	}{
		{"no order in time", func(f *frozen) { f.emergency(500) }, "release_expired"},
		{"no answer in time", func(f *frozen) { f.appealed(410) }, "release_unanswered"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := frozenHolder(t)
			tt.change(f)
			// Anyone can do it, so this is a stranger's key.
			stranger := keypair.MustRandom()
			f.server.Accounts[stranger.Address()] = true
			t.Setenv(holderKey, stranger.Seed())
			f.server.OnSend = func(xdr.Operation) {
				f.fields["ending"], f.open, f.server.Lines[f.holder.Address()] = fakerpc.U32(1), 0, 1
			}
			code, out, errs := f.run("release-late", "--case", "2", "--holder", f.holder.Address())
			says(t, code, out, errs, exitComplete, "case 2 is closed", "can send again")
			call := f.server.Sent[0].Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
			if len(f.server.Sent) != 1 || string(call.FunctionName) != tt.want {
				t.Errorf("sent %s", call.FunctionName)
			}
		})
	}
}

func TestHolderMistakesSendNothingAndNeverShowAKey(t *testing.T) {
	stranger := keypair.MustRandom()
	for _, tt := range []struct {
		name string
		run  func(*testing.T, *frozen) (int, string, string)
		want string
	}{
		{"appeal with another key", func(t *testing.T, f *frozen) (int, string, string) {
			t.Setenv(holderKey, stranger.Seed())
			return f.run("appeal", "--case", "2", "--appeal", f.appeal)
		}, "another holder"},
		{"appeal someone else's case", func(_ *testing.T, f *frozen) (int, string, string) {
			return f.run("appeal", "--case", "1", "--appeal", f.appeal)
		}, "another holder"},
		{"appeal twice", func(_ *testing.T, f *frozen) (int, string, string) {
			f.appealed(420)
			return f.run("appeal", "--case", "2", "--appeal", f.appeal)
		}, "one appeal for each case"},
		{"appeal without a key", func(t *testing.T, f *frozen) (int, string, string) {
			t.Setenv(holderKey, "")
			return f.run("appeal", "--case", "2", "--appeal", f.appeal)
		}, holderKey},
		{"appeal without a document", func(_ *testing.T, f *frozen) (int, string, string) {
			return f.run("appeal", "--case", "2")
		}, "usage"},
		{"appeal without a case", func(_ *testing.T, f *frozen) (int, string, string) {
			return f.run("appeal", "--appeal", f.appeal)
		}, "usage"},
		{"release too early", func(_ *testing.T, f *frozen) (int, string, string) {
			f.emergency(501)
			return f.run("release-late", "--case", "2", "--holder", f.holder.Address())
		}, "the officers have until"},
		{"release without a holder", func(_ *testing.T, f *frozen) (int, string, string) {
			return f.run("release-late", "--case", "2")
		}, "usage"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := frozenHolder(t)
			code, out, errs := tt.run(t, f)
			says(t, code, out, errs, exitFailed, tt.want)
			if len(f.server.Sent) != 0 {
				t.Error("something was sent")
			}
			for _, key := range []*keypair.Full{f.holder, stranger} {
				if strings.Contains(out+errs, key.Seed()[:20]) {
					t.Error("a secret key was printed")
				}
			}
		})
	}
}

func TestACallThatMayHaveGoneThroughSaysSo(t *testing.T) {
	f := frozenHolder(t)
	f.server.FinalStatus = ""
	code, out, errs := f.run("appeal", "--case", "2", "--appeal", f.appeal)
	says(t, code, out, errs, exitFailed, "It may have gone through", "look with status")

	f = frozenHolder(t)
	f.emergency(500)
	f.server.FinalStatus = ""
	code, out, errs = f.run("release-late", "--case", "2", "--holder", f.holder.Address())
	says(t, code, out, errs, exitFailed, "It may have gone through", "look with status")
}
