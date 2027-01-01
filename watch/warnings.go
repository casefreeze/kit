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
	// Bypassed: the case is open but the holder's trustline is authorized. How it came to be so is not
	// read: the issuer's own key can do it, and so can a holder who adds a new trustline.
	Bypassed Warning = "can send"
	// Incomplete: the second step was not sent, so offers the holder already had can still be taken, and pooled tokens bought.
	Incomplete Warning = "incomplete"
	// NoTrustline: the case is open but the holder's trustline is gone. They can add it again, and unless the
	// issuer approves new trustlines the new one is not frozen.
	NoTrustline Warning = "no trustline"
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
	case trustline.Missing:
		found = append(found, NoTrustline)
	}
	if c.Lapsed(now) {
		found = append(found, Expired)
	}
	switch {
	case c.Appeal == nil || c.Decision != nil:
	case c.AnswerLate(now, answerTime):
		found = append(found, AnswerOverdue)
	default:
		found = append(found, AppealWaiting)
	}
	return found
}
