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

type pair struct {
	*bench
	second                  *keypair.Full
	order, request          string
	prepareArgs, verifyArgs []string
}

func twoPeople(t *testing.T) *pair {
	p := &pair{bench: freezing(t), second: keypair.MustRandom()}
	dir := t.TempDir()
	p.order = filepath.Join(dir, "order.txt")
	p.request = filepath.Join(dir, "request.txt")
	if err := os.WriteFile(p.order, []byte("the order"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.prepareArgs = []string{"prepare", "--officer", p.officer.Address(), "--second", p.second.Address(),
		"--holder", fakerpc.Holder, "--reason", p.reason, "--order", p.order, "--out", p.request}
	p.verifyArgs = []string{"approve", "--request", p.request, "--reason", p.reason, "--order", p.order}
	return p
}

func (p *pair) command(args ...string) (int, string, string) {
	return casefreeze(append(args, "--contract", fakerpc.Rules, "--rpc", p.server.URL)...)
}

// keys sets what is on the computer now.
func keys(t *testing.T, officer, second, issuer *keypair.Full) {
	for env, key := range map[string]*keypair.Full{officerKey: officer, secondKey: second, issuerKey: issuer} {
		value := ""
		if key != nil {
			value = key.Seed()
		}
		t.Setenv(env, value)
	}
}

func (p *pair) must(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errs := p.command(args...)
	if code != exitComplete || errs != "" {
		t.Fatalf("%s: exit %d\n%s%s", args[0], code, out, errs)
	}
	return out
}

func (p *pair) file(t *testing.T) string {
	raw, err := os.ReadFile(p.request)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestTwoOfficersFreezeFromTwoComputers(t *testing.T) {
	p := twoPeople(t)

	keys(t, nil, nil, nil) // preparing needs no key
	if out := p.must(t, p.prepareArgs...); !strings.Contains(out, "Nothing is frozen yet") || len(p.server.Sent) != 0 {
		t.Fatalf("prepare:\n%s", out)
	}
	prepared := p.file(t)

	// The second officer looks first. Nothing is signed.
	out := p.must(t, p.verifyArgs...)
	if !strings.Contains(out, fakerpc.Holder) || !strings.Contains(out, "Nothing was signed") || p.file(t) != prepared {
		t.Fatalf("looking:\n%s", out)
	}
	keys(t, nil, p.second, nil)
	p.must(t, append(p.verifyArgs, "--sign")...)
	if p.file(t) == prepared || len(p.server.Sent) != 0 {
		t.Fatal("signing should change the file and send nothing")
	}

	keys(t, p.officer, nil, p.issuer)
	out = p.must(t, "submit", "--request", p.request)
	if !strings.Contains(out, "frozen completely") || len(p.server.Sent) != 2 {
		t.Errorf("submit: %d sent\n%s", len(p.server.Sent), out)
	}
}

func TestTheSecondOfficerSignsOnlyWhatMatchesTheirDocuments(t *testing.T) {
	p := twoPeople(t)
	p.must(t, p.prepareArgs...)
	before := p.file(t)
	keys(t, nil, p.second, nil)
	for name, args := range map[string][]string{
		"another reason": {"approve", "--request", p.request, "--reason", p.order, "--order", p.order, "--sign"},
		"another order":  {"approve", "--request", p.request, "--reason", p.reason, "--order", p.reason, "--sign"},
	} {
		code, _, errs := p.command(args...)
		if code != exitFailed || !strings.Contains(errs, "nothing was signed") || p.file(t) != before {
			t.Errorf("%s: exit %d\n%s", name, code, errs)
		}
	}
}

func TestTwoPersonMistakes(t *testing.T) {
	p := twoPeople(t)
	p.must(t, p.prepareArgs...)
	prepared := p.file(t)

	stops := func(name, want string, args ...string) {
		t.Helper()
		code, out, errs := p.command(args...)
		if code != exitFailed || !strings.Contains(errs, want) {
			t.Errorf("%s: exit %d, want %q in\n%s%s", name, code, want, out, errs)
		}
		if len(p.server.Sent) != 0 {
			t.Errorf("%s: something was sent", name)
		}
		for _, key := range []*keypair.Full{p.officer, p.second, p.issuer} {
			if strings.Contains(out+errs, key.Seed()[:20]) {
				t.Errorf("%s: a secret key was printed", name)
			}
		}
	}
	sign := append(p.verifyArgs, "--sign")

	stops("preparing over a file", "already exists", p.prepareArgs...)
	if p.file(t) != prepared {
		t.Error("the file was changed")
	}
	stops("sending unsigned", "has not signed", "submit", "--request", p.request)
	keys(t, nil, nil, nil)
	stops("signing with no key", secondKey, sign...)
	keys(t, nil, p.officer, nil)
	stops("signing with the wrong key", "asks "+p.second.Address(), sign...)

	keys(t, nil, p.second, nil)
	p.must(t, sign...)
	keys(t, p.second, nil, nil)
	stops("sent by the wrong officer", "first officer", "submit", "--request", p.request)

	keys(t, p.officer, nil, nil)
	p.open = 1
	stops("a holder with a case", "--another", "submit", "--request", p.request)

	stops("approve without documents", "give --reason and --order", "approve", "--request", p.request)
	stops("a missing file", "no-such", "submit", "--request", p.request+".no-such")
	if err := os.WriteFile(p.request, []byte("edited by hand"), 0o600); err != nil {
		t.Fatal(err)
	}
	stops("a damaged file", "not an approval", "submit", "--request", p.request)

	stops("prepare without an order", "usage", "prepare", "--officer", p.officer.Address())
	stops("submit without a file", "usage", "submit")
}

func TestPrepareSaysWhatTheContractWouldRefuse(t *testing.T) {
	p := twoPeople(t)
	p.server.Call = func(_, _ string, _ []xdr.ScVal) (xdr.ScVal, string) {
		return xdr.ScVal{}, "HostError: Error(Contract, #2)"
	}
	code, _, errs := p.command(p.prepareArgs...)
	if code != exitFailed || !strings.Contains(errs, "not an officer") {
		t.Errorf("exit %d\n%s", code, errs)
	}
	if _, err := os.Stat(p.request); err == nil {
		t.Error("a file was written")
	}
}
