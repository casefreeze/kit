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
	// AppealWaiting: the holder appealed and has no answer.
	AppealWaiting Warning = "appeal waiting"
	// AnswerOverdue: the reviewer's time has passed, so anyone can release the holder.
	AnswerOverdue Warning = "answer overdue"
)

// Check looks at one case. now is the ledger time in seconds, state is the holder's trustline as
// it is now, and answerTime is how long the reviewer has to answer an appeal.
func Check(c contract.Case, state trustline.State, now, answerTime uint64) []Warning {
	if c.Ending != contract.Open {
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
	// The reviewer's time starts when there is both an appeal and an order. A freeze without an order lifts by
	// itself and a court order does not wait for the reviewer, so neither is ever overdue.
	switch {
	case c.Appeal == nil || c.Decision != nil:
	case !c.Court && c.Order != nil && now >= max(c.AppealedAt, c.OrderedAt)+answerTime:
		found = append(found, AnswerOverdue)
	default:
		found = append(found, AppealWaiting)
	}
	return found
}
