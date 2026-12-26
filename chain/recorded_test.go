package chain

import (
	"crypto/sha256"
	"os"
	"strings"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// These tests read answers the real contract gave on testnet, saved by scripts/testnet-watch.sh.
// They catch a decoder that agrees with the stand-in server but not with the network.

func recorded(t *testing.T, file string) xdr.ScVal {
	raw, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var v xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(strings.TrimSpace(string(raw)), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func recordedNames(t *testing.T) map[string]string {
	raw, err := os.ReadFile("testdata/recorded.txt")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, line := range strings.Fields(string(raw)) {
		key, value, _ := strings.Cut(line, "=")
		names[key] = value
	}
	return names
}

// The script uses the hash of a short label as each document.
func fingerprint(label string) contract.Fingerprint { return sha256.Sum256([]byte(label)) }

func TestRecordedConfig(t *testing.T) {
	names := recordedNames(t)
	client, _ := reads(t, map[string]xdr.ScVal{"config": recorded(t, "config.xdr")})
	got, err := client.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Officers) != 2 || got.Officers[0] != names["officer"] ||
		got.EmergencyWindow != 60 || got.Cooldown != 120 || got.Notice != 60 {
		t.Errorf("got %+v", got)
	}
}

func TestRecordedCases(t *testing.T) {
	names := recordedNames(t)
	read := func(file string) contract.Case {
		client, _ := reads(t, map[string]xdr.ScVal{"case": recorded(t, file)})
		c, err := client.Case(ctx, 1)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		return c
	}

	c := read("case-appealed.xdr")
	if c.Holder != names["appealed"] || c.OpenedBy != names["officer"] || c.Ending != contract.Open ||
		c.Reason != fingerprint("appeal") || c.Order == nil || *c.Order != fingerprint("order appeal") ||
		c.Appeal == nil || *c.Appeal != fingerprint("appeal") || c.Decision != nil ||
		c.OrderedAt == 0 || c.AppealedAt < c.OpenedAt || c.ExpiresAt != 0 {
		t.Errorf("appealed: %+v", c)
	}

	c = read("case-emergency.xdr")
	if c.Ending != contract.Open || c.Order != nil || c.OrderedAt != 0 || c.ExpiresAt != c.OpenedAt+60 {
		t.Errorf("emergency: %+v", c)
	}

	c = read("case-closed.xdr")
	if c.Ending != contract.Released || c.ClosedAt < c.OpenedAt || c.OpenedAt == 0 {
		t.Errorf("closed: %+v", c)
	}
}

func TestRecordedTokenName(t *testing.T) {
	names := recordedNames(t)
	client, _ := reads(t, map[string]xdr.ScVal{
		"config": recorded(t, "config.xdr"),
		"name":   recorded(t, "name.xdr"),
	})
	asset, err := client.tokenAsset(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := asset.StringCanonical(); got != names["asset"] {
		t.Errorf("got %s, want %s", got, names["asset"])
	}
}
