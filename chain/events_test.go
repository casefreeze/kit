package chain

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/casefreeze/kit/history"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

func event(ledger uint32, contract, tx string, value xdr.ScVal, topics ...xdr.ScVal) fakerpc.Event {
	return fakerpc.Event{Ledger: ledger, Contract: contract, Tx: tx, Value: value, Topics: topics}
}

func withEvents(t *testing.T) (*Client, *fakerpc.Server) {
	client, server := reads(t, map[string]xdr.ScVal{"config": fakerpc.Struct(fakerpc.Config())})
	account := fakerpc.Address(fakerpc.Second)
	set := func(ledger uint32, tx string, allowed bool) fakerpc.Event {
		return event(ledger, fakerpc.Token, tx, fakerpc.Bool(allowed), fakerpc.Symbol("set_authorized"), account)
	}
	server.Events = []fakerpc.Event{
		// The token's event comes before the rules contract's own, in the same transaction.
		set(200, "by-rules", false),
		event(200, fakerpc.Rules, "by-rules", fakerpc.Void(), fakerpc.Symbol("frozen"), account),
		set(300, "around", false),
		event(300, fakerpc.Token, "moved", fakerpc.I128(0, 5), fakerpc.Symbol("transfer"), account, account),
		set(400, "around-again", true),
		event(500, fakerpc.Token, "seized", fakerpc.I128(0, 70), fakerpc.Symbol("clawback"), account),
	}
	return client, server
}

func TestChangesSayWhoWasStoppedAndByWhom(t *testing.T) {
	for _, page := range []int{0, 1, 2, 4} {
		client, server := withEvents(t)
		server.EventsPerPage = page
		got, err := client.Changes(ctx)
		if err != nil {
			t.Fatalf("page of %d: %v", page, err)
		}
		change := func(kind history.Kind, ledger uint32, tx string, amount int64, byRules bool) history.Change {
			return history.Change{Kind: kind, Account: fakerpc.Second, Amount: amount, At: fakerpc.EventTime(ledger), Tx: tx, ByRules: byRules}
		}
		want := []history.Change{
			change(history.Stopped, 200, "by-rules", 0, true),
			change(history.Stopped, 300, "around", 0, false),
			change(history.Allowed, 400, "around-again", 0, false),
			change(history.Taken, 500, "seized", 70, false),
		}
		if !slices.Equal(got.Changes, want) {
			t.Errorf("page of %d: got %+v", page, got.Changes)
		}
		// The first 20 ledgers are skipped, and counted as not looked at.
		if got.Since != fakerpc.OldestTime+120 || got.Until != fakerpc.LatestTime {
			t.Errorf("covers %d to %d", got.Since, got.Until)
		}
	}
}

// A full page ends inside a ledger, and the rest of that ledger is on the next page, also when it is the
// newest one. The rules contract's event comes after the token's, so losing it would turn a freeze made
// by the rules into one made around them.
func TestChangesReadAPageBoundaryInsideALedger(t *testing.T) {
	account := fakerpc.Address(fakerpc.Second)
	set := func(ledger uint32, tx string) fakerpc.Event {
		return event(ledger, fakerpc.Token, tx, fakerpc.Bool(false), fakerpc.Symbol("set_authorized"), account)
	}
	for page := 1; page <= 7; page++ {
		client, server := reads(t, map[string]xdr.ScVal{"config": fakerpc.Struct(fakerpc.Config())})
		server.Events = []fakerpc.Event{
			set(300, "a"), set(300, "b"), set(300, "c"),
			set(fakerpc.LatestLedger, "d"), set(fakerpc.LatestLedger, "e"),
			event(fakerpc.LatestLedger, fakerpc.Rules, "e", fakerpc.Void(), fakerpc.Symbol("frozen"), account),
		}
		server.EventsPerPage = page
		got, err := client.Changes(ctx)
		if err != nil {
			t.Fatalf("page of %d: %v", page, err)
		}
		var read []string
		for _, change := range got.Changes {
			read = append(read, change.Tx)
		}
		if !slices.Equal(read, []string{"a", "b", "c", "d", "e"}) {
			t.Errorf("page of %d: read %v", page, read)
		} else if !got.Changes[4].ByRules {
			t.Errorf("page of %d: the newest freeze is not seen as made by the rules", page)
		}
	}
}

// Without the events of ordinary transactions, a freeze made with the issuer's key leaves nothing behind,
// and an empty reading would pass for a quiet one.
func TestChangesNeedTheEventsOfOrdinaryTransactions(t *testing.T) {
	for name, server := range map[string][2]uint32{
		"at no time":   {fakerpc.LatestLedger + 1, 0},
		"only lately":  {500, 0},
		"no longer":    {0, 500},
		"at both ends": {0, 0},
	} {
		client, fake := withEvents(t)
		fake.ClassicFrom, fake.ClassicUntil = server[0], server[1]
		_, err := client.Changes(ctx)
		if name == "at both ends" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
		} else if !errors.Is(err, errNoClassicEvents) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestChangesFailWhenTheServerStopsShort(t *testing.T) {
	client, server := withEvents(t)
	server.EventsPerPage, server.StopShort = 2, true
	if _, err := client.Changes(ctx); err == nil || !strings.Contains(err.Error(), "stopped before the latest ledger") {
		t.Errorf("got %v", err)
	}
}
