package chain

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// leaving is a contract whose people can give the token back.
type leaving struct {
	one, two, reviewer *keypair.Full
	back               contract.HandBack
	client             *Client
	server             *fakerpc.Server
}

func newLeaving(t *testing.T) *leaving {
	l := &leaving{one: keypair.MustRandom(), two: keypair.MustRandom(), reviewer: keypair.MustRandom()}
	config := fakerpc.Config()
	config["officers"] = fakerpc.List(fakerpc.Address(l.one.Address()), fakerpc.Address(l.two.Address()))
	config["reviewer"] = fakerpc.Address(l.reviewer.Address())
	l.client, l.server = reads(t, map[string]xdr.ScVal{
		"config":    fakerpc.Struct(config),
		"name":      fakerpc.Text("FAIR:" + fakerpc.Issuer),
		"admin":     fakerpc.Address(fakerpc.Rules),
		"hand_back": fakerpc.Void(),
		"freeze":    fakerpc.U64(1),
	})
	for _, account := range []string{l.one.Address(), l.two.Address(), l.reviewer.Address(), fakerpc.Issuer} {
		l.server.Accounts[account] = true
	}
	l.server.Approvals = fakerpc.ForHandBack(l.reviewer.Address())
	l.server.Result = fakerpc.Void()
	l.back = contract.HandBack{Officer: l.one.Address(), Second: l.two.Address(), Issuer: fakerpc.Issuer}
	return l
}

func (l *leaving) prepare(t *testing.T) Approval {
	t.Helper()
	a, err := l.client.PrepareApproval(ctx, l.back)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// signedBy passes the request round these people, each on their own computer.
func (l *leaving) signedBy(t *testing.T, a Approval, people ...*keypair.Full) Approval {
	t.Helper()
	for _, person := range people {
		signed, err := l.client.SignApproval(ctx, roundTrip(t, a), person)
		if err != nil {
			t.Fatal(err)
		}
		a = signed
	}
	return a
}

func (l *leaving) send(t *testing.T, a Approval) error {
	t.Helper()
	return l.client.Writer(l.one).WithApproval(roundTrip(t, a)).HandBack(ctx, l.one.Address(), l.two.Address())
}

func TestHandingBackAcrossThreeComputers(t *testing.T) {
	// Either may sign first.
	for _, reviewerFirst := range []bool{false, true} {
		l := newLeaving(t)
		prepared := l.prepare(t)
		if got := waiting(t, prepared); !slices.Equal(got, []string{l.two.Address(), l.reviewer.Address()}) {
			t.Fatalf("waiting for %v", got)
		}
		asked, err := l.client.Inspect(ctx, roundTrip(t, prepared))
		if err != nil || asked != contract.JointCall(l.back) {
			t.Fatalf("got %+v, %v", asked, err)
		}
		people := []*keypair.Full{l.two, l.reviewer}
		if reviewerFirst {
			slices.Reverse(people)
		}
		half := l.signedBy(t, prepared, people[0])
		if got := waiting(t, half); !slices.Equal(got, []string{people[1].Address()}) || len(waiting(t, prepared)) != 2 {
			t.Fatalf("after one signature, waiting for %v", got)
		}
		signed := l.signedBy(t, half, people[1])
		for _, entry := range signed.entries {
			if until := entry.Credentials.Address.SignatureExpirationLedger; until != 1+3*17_280 {
				t.Errorf("good until ledger %d, want about three days", until)
			}
		}
		// The first officer's computer has no other key. The stand-in server checks every signature.
		if err := l.send(t, signed); err != nil {
			t.Fatal(err)
		}
		if len(l.server.Sent) != 1 {
			t.Fatalf("%d sent", len(l.server.Sent))
		}
		call := l.server.Sent[0].Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
		if to, err := addressString(call.Args[2]); err != nil || call.FunctionName != "hand_back" || to != fakerpc.Issuer {
			t.Fatalf("sent %s to %s, %v", call.FunctionName, to, err)
		}
	}
}

func TestHandingBackWithEveryKeyInOnePlace(t *testing.T) {
	l := newLeaving(t)
	if err := l.client.Writer(l.one, l.two, l.reviewer).HandBack(ctx, l.one.Address(), l.two.Address()); err != nil || len(l.server.Sent) != 1 {
		t.Fatalf("%v, %d sent", err, len(l.server.Sent))
	}
	if err := l.client.Writer(l.one, l.two).HandBack(ctx, l.one.Address(), l.two.Address()); err == nil || len(l.server.Sent) != 1 {
		t.Errorf("without the reviewer: %v, %d sent", err, len(l.server.Sent))
	}
	if err := l.client.Writer(l.one).HandBack(ctx, l.one.Address(), l.one.Address()); !errors.Is(err, contract.ErrSecondOfficerNeeded) {
		t.Errorf("one officer twice: %v", err)
	}
}

func TestAHandBackIsNotSentUntilEveryoneHasSigned(t *testing.T) {
	l := newLeaving(t)
	for _, only := range []struct{ signs, missing *keypair.Full }{{l.two, l.reviewer}, {l.reviewer, l.two}} {
		err := l.send(t, l.signedBy(t, l.prepare(t), only.signs))
		if err == nil || !strings.Contains(err.Error(), only.missing.Address()+" has not signed") || len(l.server.Sent) != 0 {
			t.Errorf("got %v, %d sent", err, len(l.server.Sent))
		}
	}
	late := l.signedBy(t, l.prepare(t), l.two, l.reviewer)
	late.entries[1].Credentials.Address.SignatureExpirationLedger = 1
	if err := l.send(t, late); err == nil || !strings.Contains(err.Error(), "run out") || len(l.server.Sent) != 0 {
		t.Errorf("one signature too old: %v", err)
	}
}

func TestWhoMaySignAHandBack(t *testing.T) {
	l := newLeaving(t)
	spare, stranger := keypair.MustRandom(), keypair.MustRandom()
	prepared := l.prepare(t)
	for name, key := range map[string]*keypair.Full{"the first officer": l.one, "a stranger": stranger} {
		if _, err := l.client.SignApproval(ctx, prepared, key); err == nil {
			t.Errorf("%s signed", name)
		}
	}
	// The reviewer's first key is switched off, and a spare is there.
	l.server.Keys[l.reviewer.Address()] = fakerpc.AccountKeys{Others: map[string]uint32{spare.Address(): 1, l.one.Address(): 1}}
	if _, err := l.client.SignApproval(ctx, prepared, l.reviewer); err == nil {
		t.Error("a switched-off key signed")
	}
	if _, err := l.client.SignApproval(ctx, prepared, l.one); err == nil {
		t.Error("an officer's key signed for the reviewer")
	}
	if err := l.send(t, l.signedBy(t, prepared, l.two, spare)); err != nil {
		t.Errorf("with the spare: %v", err)
	}
}

// A wrong address could never be undone, whoever put it there.
func TestATokenGoesBackOnlyToItsIssuer(t *testing.T) {
	l := newLeaving(t)
	_, args, err := jointArgs(l.back)
	if err != nil {
		t.Fatal(err)
	}
	args[2] = fakerpc.Address(fakerpc.Holder)
	call, err := l.client.rulesCall("hand_back", args...)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := Approval{fakerpc.ForHandBack(l.reviewer.Address())(call)[1:]}
	for _, key := range []*keypair.Full{l.two, l.reviewer} {
		if _, err := l.client.SignApproval(ctx, elsewhere, key); err == nil || !strings.Contains(err.Error(), "not its issuer") {
			t.Errorf("got %v", err)
		}
	}
	// A dishonest server swaps the address.
	l.server.Approvals = func(xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry { return elsewhere.entries }
	if _, err := l.client.PrepareApproval(ctx, l.back); !errors.Is(err, ErrRefusedToSign) {
		t.Errorf("preparing: %v", err)
	}
	l.back.Issuer = fakerpc.Holder
	l.server.Accounts[fakerpc.Holder] = true
	l.server.Approvals = fakerpc.ForHandBack(l.reviewer.Address())
	if _, err := l.client.PrepareApproval(ctx, l.back); err == nil || !strings.Contains(err.Error(), "not its issuer") {
		t.Errorf("asking for another address: %v", err)
	}
}

func TestAHandBackAsksExactlyTheSecondOfficerAndTheReviewer(t *testing.T) {
	l := newLeaving(t)
	good := l.prepare(t).entries
	for name, entries := range map[string][]xdr.SorobanAuthorizationEntry{
		"no reviewer":       good[:1],
		"no second officer": good[1:],
		"one person twice":  {good[0], good[0]},
		"a third person":    append(slices.Clone(good), fakerpc.ByAddress(*good[0].RootInvocation.Function.ContractFn, *fakerpc.Address(fakerpc.Holder).Address)),
	} {
		if _, err := l.client.Inspect(ctx, Approval{entries}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// Two calls in one file.
	call := *good[0].RootInvocation.Function.ContractFn
	call.FunctionName = "release"
	mixed := []xdr.SorobanAuthorizationEntry{good[0], fakerpc.ByAddress(call, *fakerpc.Address(l.reviewer.Address()).Address)}
	if _, err := l.client.Inspect(ctx, Approval{mixed}); err == nil || !strings.Contains(err.Error(), "more than one call") {
		t.Errorf("two calls: %v", err)
	}
}

func TestNoHandBackToAnIssuerNobodyCanSignFor(t *testing.T) {
	l := newLeaving(t)
	signed := l.signedBy(t, l.prepare(t), l.two, l.reviewer)
	l.server.Keys[fakerpc.Issuer] = fakerpc.AccountKeys{Own: 0}
	if _, err := l.client.PrepareApproval(ctx, l.back); err == nil || !strings.Contains(err.Error(), "nobody can sign") {
		t.Errorf("preparing: %v", err)
	}
	// Locked after everyone signed.
	if err := l.send(t, signed); err == nil || !strings.Contains(err.Error(), "nobody can sign") || len(l.server.Sent) != 0 {
		t.Errorf("sending: %v, %d sent", err, len(l.server.Sent))
	}
}

// An officer who goes on using the old contract is told so, and not only that a permission is missing.
func TestAContractThatWasHandedBackSaysSo(t *testing.T) {
	l := newLeaving(t)
	answers := l.server.Call
	admin := fakerpc.Issuer
	l.server.Call = func(target, function string, args []xdr.ScVal) (xdr.ScVal, string) {
		switch function {
		case "freeze":
			return xdr.ScVal{}, "HostError: Error(Auth, InvalidAction)\n\nEvent log: ..."
		case "admin":
			return fakerpc.Address(admin), ""
		}
		return answers(target, function, args)
	}
	freeze := func() error {
		_, err := l.client.Writer(l.one).Freeze(ctx, l.one.Address(), fakerpc.Holder, reason)
		return err
	}
	if err := freeze(); !errors.Is(err, ErrHandedBack) || !strings.Contains(err.Error(), fakerpc.Issuer) {
		t.Errorf("got %v", err)
	}
	// The same failure while the contract does run the token is something else.
	admin = fakerpc.Rules
	if err := freeze(); err == nil || errors.Is(err, ErrHandedBack) {
		t.Errorf("got %v", err)
	}
}
