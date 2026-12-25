// Package watch says what needs a person's attention. Very little happens by itself in CaseFreeze,
// so somebody has to look.
package watch

import (
	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

// Warning is one thing that needs attention.
type Warning string

const (
	// Bypassed: the case is open but the holder can send, so someone went around the contract.
	Bypassed Warning = "bypassed"
	// Incomplete: the second step was not sent, so offers the holder already had can still be taken.
	Incomplete Warning = "incomplete"
	// Expired: nobody attached an order in time and nobody has lifted the freeze yet.
	Expired Warning = "expired"
	// AppealWaiting: the holder appealed and has no answer. The contract keeps no appeal date, so
	// this cannot say how long it has waited.
	AppealWaiting Warning = "appeal waiting"
)

// Check looks at one case. now is the ledger time in seconds, and state is the holder's
// trustline as it is now.
func Check(c contract.Case, state trustline.State, now uint64) []Warning {
	if c.Closed {
		return nil
	}
	var found []Warning
	switch state {
	case trustline.Authorized:
		found = append(found, Bypassed)
	case trustline.Limited:
		found = append(found, Incomplete)
	}
	if c.Order == nil && now >= c.ExpiresAt {
		found = append(found, Expired)
	}
	if c.Appeal != nil && c.Decision == nil {
		found = append(found, AppealWaiting)
	}
	return found
}
