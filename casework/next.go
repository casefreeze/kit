package casework

import "github.com/casefreeze/kit/contract"

// Step is what happens to a case next, as its holder sees it. Everything that tells a holder about their case uses
// this, so that no two of them say different things.
type Step int

const (
	// Closed means the case is over.
	Closed Step = iota
	// TimeRanOut means nobody acted in time, so anyone can release the holder.
	TimeRanOut
	// AnswerPending means the reviewer's time to answer the appeal is running.
	AnswerPending
	// OrderPending means no second officer has attached an order yet.
	OrderPending
	// CourtOrder means the order is from a court, so only two officers can release the holder.
	CourtOrder
	// Answered means the reviewer answered and the case stays open.
	Answered
	// Ordered means there is an order and no appeal.
	Ordered
)

// Next says what happens next to a case. by is when the time for it ends, and zero for a step with no time limit.
// answerTime is the reviewer's, and now is the ledger's time.
func Next(c contract.Case, answerTime, now uint64) (step Step, by uint64) {
	due, running := c.AnswerDue(answerTime)
	switch {
	case c.Ending != contract.Open:
		return Closed, 0
	case c.Lapsed(now) || c.AnswerLate(now, answerTime):
		return TimeRanOut, 0
	case running:
		return AnswerPending, due
	case c.Order == nil:
		return OrderPending, c.ExpiresAt
	case c.Court:
		return CourtOrder, 0
	case c.Decision != nil:
		return Answered, 0
	}
	return Ordered, 0
}

// CanAppeal says whether an appeal is still of use: a case takes one, and a freeze that has run out needs none.
func CanAppeal(c contract.Case, now uint64) bool {
	return c.Ending == contract.Open && c.Appeal == nil && !c.Lapsed(now)
}
