package chain

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/casefreeze/kit/trustline"
	"github.com/stellar/go-stellar-sdk/xdr"
)

var ctx = context.Background()

// reads returns a client on a server that answers each function with a fixed value.
func reads(t *testing.T, answers map[string]xdr.ScVal) (*Client, *fakerpc.Server) {
	server := fakerpc.New(t)
	server.Call = func(_, function string, _ []xdr.ScVal) (xdr.ScVal, string) {
		v, ok := answers[function]
		if !ok {
			return v, "HostError: no such function " + function
		}
		return v, ""
	}
	client, err := New(server.URL, fakerpc.Rules)
	if err != nil {
		t.Fatal(err)
	}
	return client, server
}

func TestConfig(t *testing.T) {
	client, _ := reads(t, map[string]xdr.ScVal{"config": fakerpc.Struct(fakerpc.Config())})
	got, err := client.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Token != fakerpc.Token || got.Reviewer != fakerpc.Reviewer ||
		!slices.Equal(got.Officers, []string{fakerpc.Officer, fakerpc.Second}) ||
		got.EmergencyWindow != 90 || got.Cooldown != 180 || got.Notice != 60 {
		t.Errorf("got %+v", got)
	}
}

func TestCase(t *testing.T) {
	fields := fakerpc.Case(fakerpc.Holder)
	fields["court"] = fakerpc.Bool(true)
	fields["appeal"] = fakerpc.Hash(3)
	fields["taken"] = fakerpc.I128(0, 250)
	fields["appealed_at"] = fakerpc.U64(120)
	client, _ := reads(t, map[string]xdr.ScVal{"case": fakerpc.Struct(fields)})

	got, err := client.Case(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Holder != fakerpc.Holder || got.OpenedBy != fakerpc.Officer || !got.Court ||
		got.Taken != 250 || got.OrderedAt != 100 || got.AppealedAt != 120 || got.Ending != contract.Open {
		t.Errorf("got %+v", got)
	}
	if got.Reason[0] != 1 || got.Order == nil || got.Order[0] != 2 || got.Appeal == nil || got.Appeal[31] != 3 {
		t.Errorf("fingerprints: %+v", got)
	}
	if got.Decision != nil {
		t.Errorf("decision should be empty, got %v", got.Decision)
	}
}

func TestCaseRefusesWhatItDoesNotUnderstand(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(map[string]xdr.ScVal)
		want   string
	}{
		{"a missing field", func(f map[string]xdr.ScVal) { delete(f, "ending") }, `"ending" is missing`},
		{"a wrong type", func(f map[string]xdr.ScVal) { f["court"] = fakerpc.U32(1) }, `"court"`},
		{"a short fingerprint", func(f map[string]xdr.ScVal) { f["reason"] = fakerpc.Void() }, `"reason"`},
		{"an ending from a newer contract", func(f map[string]xdr.ScVal) { f["ending"] = fakerpc.U32(9) }, "unknown ending"},
		{"a negative amount", func(f map[string]xdr.ScVal) { f["taken"] = fakerpc.I128(-1, 1) }, `"taken"`},
		{"an amount too big", func(f map[string]xdr.ScVal) { f["taken"] = fakerpc.I128(0, 1<<63) }, `"taken"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fields := fakerpc.Case(fakerpc.Holder)
			tt.change(fields)
			client, _ := reads(t, map[string]xdr.ScVal{"case": fakerpc.Struct(fields)})
			_, err := client.Case(ctx, 1)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error about %s", err, tt.want)
			}
		})
	}
}

func TestSmallReads(t *testing.T) {
	client, _ := reads(t, map[string]xdr.ScVal{
		"case_count": fakerpc.U64(7),
		"open_cases": fakerpc.U32(2),
		"bypassed":   fakerpc.Bool(true),
	})
	if n, err := client.CaseCount(ctx); err != nil || n != 7 {
		t.Errorf("case count: %d, %v", n, err)
	}
	if n, err := client.OpenCases(ctx, fakerpc.Holder); err != nil || n != 2 {
		t.Errorf("open cases: %d, %v", n, err)
	}
	if b, err := client.Bypassed(ctx, fakerpc.Holder); err != nil || !b {
		t.Errorf("bypassed: %v, %v", b, err)
	}
	if _, err := client.OpenCases(ctx, "someone"); err == nil {
		t.Error("a bad holder address was accepted")
	}
}

func TestAFailedReadIsAnError(t *testing.T) {
	client, server := reads(t, nil)
	server.Call = func(_, _ string, _ []xdr.ScVal) (xdr.ScVal, string) {
		return xdr.ScVal{}, "HostError: Error(Contract, #4)\nlong trace"
	}
	if _, err := client.Case(ctx, 9); !errors.Is(err, contract.ErrNoSuchCase) {
		t.Errorf("got %v, want ErrNoSuchCase", err)
	}
	if _, err := client.CaseCount(ctx); err == nil || strings.Contains(err.Error(), "long trace") {
		t.Errorf("got %v, want the first line of the error", err)
	}
	server.Time = 0
	if _, err := client.LedgerTime(ctx); err == nil {
		t.Error("a ledger without a time was accepted")
	}
}

func TestAnUnreachableServerIsAnError(t *testing.T) {
	client, err := New("http://127.0.0.1:1", fakerpc.Rules)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CaseCount(ctx); err == nil {
		t.Error("want an error")
	}
}

func TestNewNeedsAContractAddress(t *testing.T) {
	if _, err := New(TestnetRPC, fakerpc.Holder); err == nil {
		t.Error("an account address was accepted")
	}
}

func TestTrustline(t *testing.T) {
	for _, tt := range []struct {
		name  string
		flags []uint32 // empty means no trustline
		want  trustline.State
	}{
		{"authorized", []uint32{1}, trustline.Authorized},
		{"frozen by the asset contract", []uint32{2}, trustline.Limited},
		{"fully revoked", []uint32{0}, trustline.Revoked},
		{"clawback does not change the answer", []uint32{4 | 2}, trustline.Limited},
		{"deleted", nil, trustline.Missing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, server := reads(t, map[string]xdr.ScVal{
				"config": fakerpc.Struct(fakerpc.Config()),
				"name":   fakerpc.Text("FAIR:" + fakerpc.Issuer),
			})
			for _, f := range tt.flags {
				server.Lines[fakerpc.Holder] = f
			}
			got, err := client.Trustline(ctx, fakerpc.Holder)
			if err != nil || got != tt.want {
				t.Errorf("got %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

func TestTrustlineOfAContractHolder(t *testing.T) {
	for authorized, want := range map[bool]trustline.State{true: trustline.Authorized, false: trustline.Revoked} {
		client, _ := reads(t, map[string]xdr.ScVal{
			"config":     fakerpc.Struct(fakerpc.Config()),
			"authorized": fakerpc.Bool(authorized),
		})
		got, err := client.Trustline(ctx, fakerpc.Vault)
		if err != nil || got != want {
			t.Errorf("authorized %v: got %v, %v; want %v", authorized, got, err, want)
		}
	}
}

func TestTrustlineNeedsAClassicAssetName(t *testing.T) {
	for _, name := range []string{"native", "FAIR:nobody"} {
		client, _ := reads(t, map[string]xdr.ScVal{
			"config": fakerpc.Struct(fakerpc.Config()),
			"name":   fakerpc.Text(name),
		})
		if _, err := client.Trustline(ctx, fakerpc.Holder); err == nil {
			t.Errorf("a token named %q was accepted", name)
		}
	}
}
