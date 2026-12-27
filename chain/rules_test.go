package chain

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

const fair = "FAIR:"

// governed is a chain where the FAIR token's asset contract takes orders from admin.
func governed(t *testing.T, admin string) (server *fakerpc.Server, token string) {
	asset, err := xdr.NewCreditAsset("FAIR", fakerpc.Issuer)
	if err != nil {
		t.Fatal(err)
	}
	if token, err = tokenAddress(asset); err != nil {
		t.Fatal(err)
	}
	config := fakerpc.Config()
	config["token"] = fakerpc.Address(token)
	server = fakerpc.New(t)
	server.Contracts[token] = true
	server.Call = func(id, function string, _ []xdr.ScVal) (xdr.ScVal, string) {
		switch {
		case id == token && function == "admin":
			return fakerpc.Address(admin), ""
		case id == fakerpc.Rules && function == "config":
			return fakerpc.Struct(config), ""
		}
		return xdr.ScVal{}, "HostError: no such function " + function
	}
	return server, token
}

func TestFindRules(t *testing.T) {
	server, _ := governed(t, fakerpc.Rules)
	rules, err := FindRules(ctx, server.URL, fair+fakerpc.Issuer)
	if err != nil || rules != fakerpc.Rules {
		t.Errorf("got %q, %v", rules, err)
	}
}

func TestFindRulesSaysWhyThereAreNone(t *testing.T) {
	ask := func(server *fakerpc.Server, token string) error {
		t.Helper()
		rules, err := FindRules(ctx, server.URL, token)
		if rules != "" {
			t.Errorf("found %s", rules)
		}
		return err
	}
	server, token := governed(t, fakerpc.Issuer)
	if err := ask(server, fair+fakerpc.Issuer); !errors.Is(err, ErrNoRules) || !strings.Contains(err.Error(), fakerpc.Issuer) {
		t.Errorf("run by its issuer: %v", err)
	}
	server.Contracts[token] = false
	if err := ask(server, fair+fakerpc.Issuer); !errors.Is(err, ErrNoRules) || !strings.Contains(err.Error(), "no asset contract") {
		t.Errorf("no asset contract: %v", err)
	}
	server, _ = governed(t, fakerpc.Vault)
	if err := ask(server, fair+fakerpc.Issuer); err == nil || !strings.Contains(err.Error(), "may not be a CaseFreeze") {
		t.Errorf("run by another contract: %v", err)
	}
	server, _ = governed(t, fakerpc.Rules)
	call := server.Call
	server.Call = func(id, function string, args []xdr.ScVal) (xdr.ScVal, string) {
		if function == "config" {
			return fakerpc.Struct(fakerpc.Config()), ""
		}
		return call(id, function, args)
	}
	if err := ask(server, fair+fakerpc.Issuer); !errors.Is(err, ErrNoRules) || !strings.Contains(err.Error(), "another token") {
		t.Errorf("rules for another token: %v", err)
	}
	for _, token := range []string{"", "FAIR", fair + "GABC", ":" + fakerpc.Issuer} {
		if err := ask(server, token); err == nil || !strings.Contains(err.Error(), "CODE:ISSUER") {
			t.Errorf("%q: %v", token, err)
		}
	}
}

func TestFindRulesNeverSaysNoneWhenItCouldNotLook(t *testing.T) {
	_, err := FindRules(ctx, "http://127.0.0.1:1", fair+fakerpc.Issuer)
	if err == nil || errors.Is(err, ErrNoRules) {
		t.Errorf("got %v", err)
	}
	// The server answers for the token and is gone when asked about the contract that runs it.
	server, _ := governed(t, fakerpc.Rules)
	call := server.Call
	server.Call = func(id, function string, args []xdr.ScVal) (xdr.ScVal, string) {
		if function == "config" {
			panic(http.ErrAbortHandler)
		}
		return call(id, function, args)
	}
	_, err = FindRules(ctx, server.URL, fair+fakerpc.Issuer)
	if !errors.Is(err, errNoAnswer) || strings.Contains(err.Error(), "may not be") {
		t.Errorf("got %v", err)
	}
}
