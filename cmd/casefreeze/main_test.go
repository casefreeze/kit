package main

import (
	"context"
	"strings"
	"testing"

	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

func casefreeze(args ...string) (code int, out, errs string) {
	var o, e strings.Builder
	code = run(context.Background(), args, &o, &e)
	return code, o.String(), e.String()
}

// oneCase serves a contract with one ordered case, on a holder whose trustline has these flags.
func oneCase(t *testing.T, flags uint32) *fakerpc.Server {
	server := fakerpc.New(t)
	server.Lines[fakerpc.Holder] = flags
	server.Call = func(_, function string, _ []xdr.ScVal) (xdr.ScVal, string) {
		switch function {
		case "case_count":
			return fakerpc.U64(1), ""
		case "case":
			return fakerpc.Struct(fakerpc.Case(fakerpc.Holder)), ""
		case "config":
			return fakerpc.Struct(fakerpc.Config()), ""
		case "name":
			return fakerpc.Text("FAIR:" + fakerpc.Issuer), ""
		}
		return xdr.ScVal{}, "HostError: no such function " + function
	}
	return server
}

func TestWatchIsQuietWhenNothingNeedsAttention(t *testing.T) {
	server := oneCase(t, 0)
	code, out, errs := casefreeze("watch", "--contract", fakerpc.Rules, "--rpc", server.URL)
	if code != exitQuiet || errs != "" || out != "cases: 1, open: 1, needing attention: 0\n" {
		t.Errorf("exit %d\n%s%s", code, out, errs)
	}
}

// The holder can add the trustline again, and the new one may not be frozen.
func TestWatchIsNotQuietWhenTheTrustlineIsGone(t *testing.T) {
	server := oneCase(t, 0)
	delete(server.Lines, fakerpc.Holder)
	code, out, _ := casefreeze("watch", "--contract", fakerpc.Rules, "--rpc", server.URL)
	if code != exitAttention || !strings.Contains(out, "needing attention: 1") || !strings.Contains(out, "no trustline") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestWatchSaysWhatNeedsAttention(t *testing.T) {
	server := oneCase(t, 1)
	code, out, _ := casefreeze("watch", "--contract", fakerpc.Rules, "--rpc", server.URL)
	if code != exitAttention {
		t.Errorf("exit %d", code)
	}
	for _, want := range []string{"needing attention: 1", "case 1  holder " + fakerpc.Holder, "can send", "trustline is authorized", "refreeze"} {
		if !strings.Contains(out, want) {
			t.Errorf("output has no %q:\n%s", want, out)
		}
	}
}

func TestWatchNeverSaysQuietWhenItCouldNotLook(t *testing.T) {
	code, out, errs := casefreeze("watch", "--contract", fakerpc.Rules, "--rpc", "http://127.0.0.1:1")
	if code != exitFailed || out != "" || !strings.Contains(errs, "could not check") {
		t.Errorf("exit %d\n%s%s", code, out, errs)
	}
}

func TestBadInput(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"release"},
		{"freeze"},
		{"revoke", "--contract", fakerpc.Rules},
		{"watch"},
		{"watch", "--contract", "not-an-address"},
		{"watch", "--contract", fakerpc.Rules, "extra"},
		{"watch", "--unknown"},
	} {
		code, out, errs := casefreeze(args...)
		if code != exitFailed || out != "" || errs == "" {
			t.Errorf("%q: exit %d, out %q, errs %q", args, code, out, errs)
		}
	}
}

func TestEveryWarningHasAMeaning(t *testing.T) {
	if len(meaning) != 6 {
		t.Errorf("%d warnings are explained, want all 6", len(meaning))
	}
}
