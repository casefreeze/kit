package fakerpc

import (
	"time"

	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Event is one event the server remembers. Give them in the order they happened.
type Event struct {
	Ledger   uint32
	Contract string
	Tx       string
	Topics   []xdr.ScVal
	Value    xdr.ScVal
}

// The ledgers the server says it keeps.
const (
	OldestLedger = 100
	LatestLedger = 1000
	// OldestTime and LatestTime are when those two closed.
	OldestTime = 1_800_000_000
	LatestTime = 1_800_004_500
)

// EventTime is when the ledger of an event closed.
func EventTime(ledger uint32) uint64 { return OldestTime + uint64(ledger-OldestLedger)*5 }

func (s *Server) health() any {
	return map[string]any{
		"status": "healthy", "latestLedger": LatestLedger, "oldestLedger": OldestLedger, "ledgerRetentionWindow": 1000,
		"latestLedgerCloseTime": "1800004500", "oldestLedgerCloseTime": "1800000000",
	}
}

// events serves EventsPerPage at a time. A cursor carries on after that many events. A page that is
// not full ends at the latest ledger, as on the real network, unless StopShort keeps it where it is.
func (s *Server) events(cursor string) (any, error) {
	from := 0
	if cursor != "" {
		parsed, err := protocol.ParseCursor(cursor)
		if err != nil {
			return nil, err
		}
		from = int(parsed.Event)
	}
	size := s.EventsPerPage
	if size == 0 {
		size = len(s.Events) + 1
	}
	to := min(from+size, len(s.Events))
	found := []any{}
	for _, event := range s.Events[from:to] {
		var topics []string
		for _, topic := range event.Topics {
			encoded, err := xdr.MarshalBase64(topic)
			if err != nil {
				return nil, err
			}
			topics = append(topics, encoded)
		}
		value, err := xdr.MarshalBase64(event.Value)
		if err != nil {
			return nil, err
		}
		found = append(found, map[string]any{
			"type": "contract", "ledger": event.Ledger, "contractId": event.Contract, "txHash": event.Tx,
			"ledgerClosedAt": time.Unix(int64(EventTime(event.Ledger)), 0).UTC().Format(time.RFC3339),
			"topic":          topics, "value": value,
		})
	}
	next := protocol.Cursor{Ledger: LatestLedger, Event: uint32(to)}
	if to-from == size && to < len(s.Events) {
		next.Ledger = s.Events[to-1].Ledger
	}
	if s.StopShort {
		next = protocol.Cursor{Ledger: OldestLedger}
	}
	return map[string]any{
		"events": found, "cursor": next.String(), "latestLedger": LatestLedger, "oldestLedger": OldestLedger,
		"latestLedgerCloseTime": "1800004500", "oldestLedgerCloseTime": "1800000000",
	}, nil
}
