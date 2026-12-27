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

// departure is a token on its way back to its issuer.
type departure struct {
	*pair
	reviewer *keypair.Full
	admin    string
	refusal  string
	asset    string
	prepare  []string
}

func newDeparture(t *testing.T) *departure {
	d := &departure{pair: twoPeople(t), reviewer: keypair.MustRandom(), admin: fakerpc.Rules}
	d.asset = "FAIR:" + d.issuer.Address()
	d.server.Accounts[d.reviewer.Address()] = true
	d.server.Approvals = fakerpc.ForHandBack(d.reviewer.Address())
	d.server.Result = fakerpc.Void()
	d.server.Call = func(_, function string, _ []xdr.ScVal) (xdr.ScVal, string) {
		switch function {
		case "config":
			config := fakerpc.Config()
			config["reviewer"] = fakerpc.Address(d.reviewer.Address())
			return fakerpc.Struct(config), ""
		case "name":
			return fakerpc.Text(d.asset), ""
		case "admin":
			return fakerpc.Address(d.admin), ""
		}
		return fakerpc.Void(), d.refusal
	}
	d.server.OnSend = func(xdr.Operation) { d.admin = d.issuer.Address() }
	d.prepare = []string{"prepare-hand-back", "--officer", d.officer.Address(), "--second", d.second.Address(), "--out", d.request}
	return d
}

func (d *departure) approve(more ...string) []string {
	return append([]string{"approve", "--request", d.request, "--asset", d.asset}, more...)
}

// computer sets the only keys there are on it.
func computer(t *testing.T, officer, second, reviewer *keypair.Full) {
	keys(t, officer, second, nil)
	seed := ""
	if reviewer != nil {
		seed = reviewer.Seed()
	}
	t.Setenv(reviewerKey, seed)
}

func TestATokenIsHandedBackFromThreeComputers(t *testing.T) {
	d := newDeparture(t)
	computer(t, nil, nil, nil)
	out := d.must(t, d.prepare...)
	for _, want := range []string{"hand back the token FAIR", d.issuer.Address(), d.reviewer.Address(), "Nothing is handed back yet"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	prepared := d.file(t)
	if out := d.must(t, d.approve()...); !strings.Contains(out, "Nothing was signed") || d.file(t) != prepared {
		t.Fatalf("looking:\n%s", out)
	}
	computer(t, nil, d.second, nil)
	if out := d.must(t, d.approve("--sign")...); !strings.Contains(out, "on to "+d.reviewer.Address()) {
		t.Errorf("the second officer:\n%s", out)
	}
	computer(t, nil, nil, d.reviewer)
	if out := d.must(t, d.approve("--sign")...); !strings.Contains(out, "Everyone has signed") {
		t.Errorf("the reviewer:\n%s", out)
	}
	computer(t, d.officer, nil, nil)
	if out := d.must(t, "submit", "--request", d.request); !strings.Contains(out, "Handed back") || len(d.server.Sent) != 1 {
		t.Errorf("submit: %d sent\n%s", len(d.server.Sent), out)
	}
}

func TestHandBackMistakes(t *testing.T) {
	d := newDeparture(t)
	stops := func(name, want string, args ...string) {
		t.Helper()
		before, _ := os.ReadFile(d.request)
		code, out, errs := d.command(args...)
		if code != exitFailed || !strings.Contains(errs, want) {
			t.Errorf("%s: exit %d, want %q in\n%s%s", name, code, want, out, errs)
		}
		if after, _ := os.ReadFile(d.request); string(after) != string(before) || len(d.server.Sent) != 0 {
			t.Errorf("%s: the file changed or something was sent", name)
		}
		for _, key := range []*keypair.Full{d.officer, d.second, d.reviewer} {
			if strings.Contains(out+errs, key.Seed()[:20]) {
				t.Errorf("%s: a secret key was printed", name)
			}
		}
	}
	stops("no file named", "usage", d.prepare[:5]...)
	d.refusal = "HostError: Error(Contract, #19)"
	stops("a case is open", "each has to be closed first", d.prepare...)
	if _, err := os.Stat(d.request); err == nil {
		t.Fatal("a file was written")
	}
	d.refusal = ""
	d.must(t, d.prepare...)

	computer(t, nil, d.second, nil)
	stops("no token named", "a hand-back, --asset", "approve", "--request", d.request, "--sign")
	stops("another token", "nothing was signed", "approve", "--request", d.request, "--asset", "FAIR:"+fakerpc.Issuer, "--sign")
	computer(t, nil, nil, nil)
	stops("no key", reviewerKey, d.approve("--sign")...)
	computer(t, nil, d.second, d.reviewer)
	stops("two keys", "set only one of", d.approve("--sign")...)
	computer(t, nil, nil, d.officer)
	stops("the first officer as reviewer", "only the second officer and the reviewer", d.approve("--sign")...)

	computer(t, nil, d.second, nil)
	d.must(t, d.approve("--sign")...)
	computer(t, d.officer, nil, nil)
	stops("sent without the reviewer", d.reviewer.Address()+" has not signed", "submit", "--request", d.request)
}

func TestAHandBackThatChangedNothingIsNotCalledDone(t *testing.T) {
	d := newDeparture(t)
	d.server.OnSend = nil
	d.must(t, d.prepare...)
	computer(t, nil, d.second, nil)
	d.must(t, d.approve("--sign")...)
	computer(t, nil, nil, d.reviewer)
	d.must(t, d.approve("--sign")...)
	computer(t, d.officer, nil, nil)
	code, out, errs := d.command("submit", "--request", d.request)
	if code != exitIncomplete || strings.Contains(out, "Handed back") || !strings.Contains(errs, "check it now") {
		t.Errorf("exit %d\n%s%s", code, out, errs)
	}
}

func TestAHandBackIsNotWrittenOverAnotherFile(t *testing.T) {
	d := newDeparture(t)
	d.request = filepath.Join(t.TempDir(), "request.txt")
	d.prepare[len(d.prepare)-1] = d.request
	d.must(t, d.prepare...)
	before := d.file(t)
	if code, _, errs := d.command(d.prepare...); code != exitFailed || !strings.Contains(errs, "already exists") || d.file(t) != before {
		t.Errorf("exit %d\n%s", code, errs)
	}
}
