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

// board is a contract whose second officer leaves and whom a new officer joins.
type board struct {
	server                     *fakerpc.Server
	one, two, reviewer, joiner *keypair.Full
	request, after             string
	// officers is what the contract lists, and changesTo what a sent change makes of it.
	officers, changesTo []*keypair.Full
}

func newBoard(t *testing.T) *board {
	b := &board{server: fakerpc.New(t), one: keypair.MustRandom(), two: keypair.MustRandom(),
		reviewer: keypair.MustRandom(), joiner: keypair.MustRandom(),
		request: filepath.Join(t.TempDir(), "change.txt")}
	b.officers = []*keypair.Full{b.one, b.two}
	b.changesTo = []*keypair.Full{b.one, b.joiner}
	b.after = b.one.Address() + "," + b.joiner.Address()
	for _, person := range []*keypair.Full{b.one, b.two, b.reviewer, b.joiner} {
		b.server.Accounts[person.Address()] = true
	}
	b.server.Call = func(_, function string, _ []xdr.ScVal) (xdr.ScVal, string) {
		if function != "config" {
			return fakerpc.Void(), ""
		}
		config := fakerpc.Config()
		var list []xdr.ScVal
		for _, officer := range b.officers {
			list = append(list, fakerpc.Address(officer.Address()))
		}
		config["officers"] = fakerpc.List(list...)
		config["reviewer"] = fakerpc.Address(b.reviewer.Address())
		return fakerpc.Struct(config), ""
	}
	b.server.Approvals = fakerpc.ForRotation(b.reviewer.Address(), b.one.Address(), b.two.Address())
	b.server.OnSend = func(xdr.Operation) { b.officers = b.changesTo }
	b.keys(t, nil, nil, nil)
	return b
}

// keys sets what is on the computer now.
func (b *board) keys(t *testing.T, officer, second, reviewer *keypair.Full) {
	for env, key := range map[string]*keypair.Full{
		officerKey: officer, secondKey: second, reviewerKey: reviewer, issuerKey: nil,
	} {
		value := ""
		if key != nil {
			value = key.Seed()
		}
		t.Setenv(env, value)
	}
}

func (b *board) command(args ...string) (int, string, string) {
	return casefreeze(append(args, "--contract", fakerpc.Rules, "--rpc", b.server.URL)...)
}

func (b *board) must(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errs := b.command(args...)
	if code != exitComplete || errs != "" {
		t.Fatalf("%s: exit %d\n%s%s", args[0], code, out, errs)
	}
	return out
}

func (b *board) stops(t *testing.T, name, want string, args ...string) {
	t.Helper()
	before, _ := os.ReadFile(b.request)
	code, out, errs := b.command(args...)
	if code != exitFailed || !strings.Contains(errs, want) {
		t.Errorf("%s: exit %d, want %q in\n%s%s", name, code, want, out, errs)
	}
	if after, _ := os.ReadFile(b.request); string(after) != string(before) {
		t.Errorf("%s: the file was changed", name)
	}
	if len(b.server.Sent) != 0 {
		t.Errorf("%s: something was sent", name)
	}
	for _, key := range []*keypair.Full{b.one, b.two, b.reviewer, b.joiner} {
		if strings.Contains(out+errs, key.Seed()[:20]) {
			t.Errorf("%s: a secret key was printed", name)
		}
	}
}

func (b *board) prepare() []string {
	return []string{"prepare-officers", "--officer", b.one.Address(), "--second", b.two.Address(),
		"--officers", b.after, "--out", b.request}
}

func (b *board) approve(extra ...string) []string {
	return append([]string{"approve-officers", "--request", b.request, "--officers", b.after}, extra...)
}

func TestChangingTheOfficersFromFourComputers(t *testing.T) {
	b := newBoard(t)
	out := b.must(t, b.prepare()...) // needs no key
	for _, want := range []string{
		b.joiner.Address() + "  (joins)", "no longer officers:\n  " + b.two.Address(),
		b.two.Address() + "  second officer", b.reviewer.Address() + "  reviewer",
		b.joiner.Address() + "  joining officer", "Only two officers", "Nothing is changed yet",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("prepare does not say %q:\n%s", want, out)
		}
	}
	prepared, err := os.ReadFile(b.request)
	if err != nil {
		t.Fatal(err)
	}
	// Looking signs nothing, and the order of the list does not matter.
	out = b.must(t, "approve-officers", "--request", b.request, "--officers", b.joiner.Address()+", "+b.one.Address())
	if after, _ := os.ReadFile(b.request); !strings.Contains(out, "Nothing was signed") || string(after) != string(prepared) {
		t.Fatalf("looking:\n%s", out)
	}

	b.keys(t, nil, b.two, nil)
	out = b.must(t, b.approve("--sign")...)
	if !strings.Contains(out, "still to sign") || strings.Contains(out, "second officer\n  "+b.two.Address()+"  ") {
		t.Errorf("after the second officer:\n%s", out)
	}
	b.keys(t, b.one, nil, nil)
	b.stops(t, "sending too early", "not everyone has signed", "submit-officers", "--request", b.request)
	b.keys(t, nil, nil, b.reviewer)
	b.must(t, b.approve("--sign")...)
	b.keys(t, b.joiner, nil, nil)
	if out = b.must(t, b.approve("--sign")...); !strings.Contains(out, "Everyone has signed") {
		t.Errorf("after the last one:\n%s", out)
	}

	b.stops(t, "sent by someone else", "first officer", "submit-officers", "--request", b.request)
	b.keys(t, b.one, nil, nil)
	out = b.must(t, "submit-officers", "--request", b.request)
	if len(b.server.Sent) != 1 || !strings.Contains(out, "Changed.") || !strings.Contains(out, b.joiner.Address()) {
		t.Errorf("submit: %d sent\n%s", len(b.server.Sent), out)
	}
}

func TestChangingTheOfficersMistakes(t *testing.T) {
	b := newBoard(t)
	b.stops(t, "a list left out", "usage:", "prepare-officers", "--officer", b.one.Address(),
		"--second", b.two.Address(), "--out", b.request)
	b.must(t, b.prepare()...)
	b.stops(t, "writing over a file", "already exists", b.prepare()...)

	b.keys(t, nil, b.two, nil)
	b.stops(t, "signing without saying who", "say who you expect",
		"approve-officers", "--request", b.request, "--sign")
	b.stops(t, "another list", "not the officers you named", "approve-officers", "--request", b.request,
		"--officers", b.one.Address()+","+b.two.Address(), "--sign")
	b.stops(t, "one name short", "not the officers you named", "approve-officers", "--request", b.request,
		"--officers", b.one.Address(), "--sign")

	b.keys(t, nil, nil, nil)
	b.stops(t, "no key", "to your secret key", b.approve("--sign")...)
	b.keys(t, nil, b.two, b.reviewer)
	b.stops(t, "two keys at once", "set only one", b.approve("--sign")...)
	b.keys(t, b.one, nil, nil)
	b.stops(t, "a key the change does not ask", "does not ask", b.approve("--sign")...)

	code, out, errs := casefreeze("approve-officers", "--request", b.request, "--officers", b.after,
		"--contract", fakerpc.Token, "--rpc", b.server.URL)
	if code != exitFailed || !strings.Contains(errs, "another contract") {
		t.Errorf("another contract: exit %d\n%s%s", code, out, errs)
	}
}

func TestAChangeTheContractDoesNotShowIsReported(t *testing.T) {
	b := newBoard(t)
	b.must(t, b.prepare()...)
	for _, person := range []*keypair.Full{b.two, b.reviewer, b.joiner} {
		b.keys(t, person, nil, nil)
		b.must(t, b.approve("--sign")...)
	}
	b.changesTo = b.officers // the list on chain stays as it was
	b.keys(t, b.one, nil, nil)
	code, out, errs := b.command("submit-officers", "--request", b.request)
	if code != exitIncomplete || !strings.Contains(errs, "lists other officers") {
		t.Errorf("exit %d\n%s%s", code, out, errs)
	}
}
