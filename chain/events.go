package chain

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/casefreeze/kit/history"
	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

const (
	eventsPage = 1000
	// startMargin keeps the first request inside what the server keeps, which moves on as we ask.
	startMargin = 20
	// secondsPerLedger is rounded up, so that the time we skip is never counted as looked at.
	secondsPerLedger = 6
)

// Changes reads what was done to the token, from the oldest ledger the server still has to the latest.
// Read it before the cases: a case opened while this runs is then among them.
//
// Any failed or unfinished read is an error, so that a freeze we could not see is never left out.
func (c *Client) Changes(ctx context.Context) (history.Log, error) {
	var none history.Log
	config, err := c.Config(ctx)
	if err != nil {
		return none, err
	}
	health, err := c.rpc.GetHealth(ctx)
	if err != nil {
		return none, fmt.Errorf("asking the RPC server what it keeps: %w", err)
	}
	if health.OldestLedger == 0 || health.LatestLedger < health.OldestLedger || health.OldestLedgerCloseTime <= 0 {
		return none, errors.New("the RPC server did not say which ledgers it keeps")
	}
	start := min(health.OldestLedger+startMargin, health.LatestLedger)
	request := protocol.GetEventsRequest{
		StartLedger: start,
		Filters:     []protocol.EventFilter{{ContractIDs: []string{config.Token, c.rules}}},
		Pagination:  &protocol.PaginationOptions{Limit: eventsPage},
	}
	log := history.Log{
		Since: uint64(health.OldestLedgerCloseTime) + uint64(start-health.OldestLedger)*secondsPerLedger,
		Until: uint64(health.LatestLedgerCloseTime),
	}
	byRules := map[string]bool{}
	for {
		resp, err := c.rpc.GetEvents(ctx, request)
		if err != nil {
			return none, fmt.Errorf("asking the RPC server for events: %w", err)
		}
		// The server does not mark these events as successful or not: it only keeps those that happened.
		for _, event := range resp.Events {
			if event.ContractID == c.rules {
				byRules[event.TransactionHash] = true
				continue
			}
			change, ours, err := changeOf(event)
			if err != nil {
				return none, fmt.Errorf("an event of transaction %s: %w", event.TransactionHash, err)
			}
			if ours {
				log.Changes = append(log.Changes, change)
			}
		}
		next, err := protocol.ParseCursor(resp.Cursor)
		if err != nil {
			return none, fmt.Errorf("the RPC server gave no place to carry on from: %w", err)
		}
		// A full page ends at its own last event, and there may be more in that ledger. Any other page
		// ends at the last ledger the server searched.
		full := len(resp.Events) > 0 && resp.Cursor == resp.Events[len(resp.Events)-1].ID
		if next.Ledger > health.LatestLedger || !full && next.Ledger == health.LatestLedger {
			break
		}
		if previous := request.Pagination.Cursor; previous != nil && *previous == next {
			return none, errors.New("the RPC server stopped before the latest ledger")
		}
		request.StartLedger, request.Pagination.Cursor = 0, &next
	}
	// Only now is every event of each transaction in hand.
	for i := range log.Changes {
		log.Changes[i].ByRules = byRules[log.Changes[i].Tx]
	}
	return log, nil
}

// changeOf reads one of the token's events. ours is false for the ones that change nobody's rights,
// such as a transfer.
func changeOf(event protocol.EventInfo) (change history.Change, ours bool, err error) {
	if len(event.TopicXDR) < 2 {
		return change, false, nil
	}
	name, err := scValue(event.TopicXDR[0])
	if err != nil {
		return change, false, err
	}
	symbol, _ := name.GetSym()
	if symbol != "set_authorized" && symbol != "clawback" {
		return change, false, nil
	}
	account, err := scValue(event.TopicXDR[1])
	if err != nil {
		return change, false, err
	}
	if change.Account, err = addressString(account); err != nil {
		return change, false, err
	}
	value, err := scValue(event.ValueXDR)
	if err != nil {
		return change, false, err
	}
	switch symbol {
	case "set_authorized":
		allowed, ok := value.GetB()
		if !ok {
			return change, false, fmt.Errorf("set_authorized: got %s, want a bool", value.Type)
		}
		change.Kind = history.Stopped
		if allowed {
			change.Kind = history.Allowed
		}
	case "clawback":
		amount, ok := amountOf(value)
		if !ok {
			return change, false, fmt.Errorf("clawback: got %s, want an amount", value.Type)
		}
		change.Kind, change.Amount = history.Taken, amount
	}
	at, err := time.Parse(time.RFC3339, event.LedgerClosedAt)
	if err != nil {
		return change, false, fmt.Errorf("its time: %w", err)
	}
	change.At, change.Tx = uint64(at.Unix()), event.TransactionHash
	return change, true, nil
}

func scValue(encoded string) (xdr.ScVal, error) {
	var v xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(encoded, &v); err != nil {
		return v, fmt.Errorf("reading it: %w", err)
	}
	return v, nil
}
