package chain

import (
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

func TestChangesFailWhenTheServerStopsShort(t *testing.T) {
	client, server := withEvents(t)
	server.EventsPerPage, server.StopShort = 2, true
	if _, err := client.Changes(ctx); err == nil || !strings.Contains(err.Error(), "stopped before the latest ledger") {
		t.Errorf("got %v", err)
	}
}
