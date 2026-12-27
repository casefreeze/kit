package contract

// Lapsed says whether an open case ran out because nobody attached an order in time. Anyone may then
// call release_expired. now is the ledger's time.
func (c Case) Lapsed(now uint64) bool {
	return c.Ending == Open && c.Order == nil && now >= c.ExpiresAt
}

// AnswerDue is when the reviewer's time to answer the appeal ends, and false when that time is not
// running. It starts when there is both an appeal and an order. A freeze without an order lifts by
// itself and a court order does not wait for the reviewer, so neither has one.
func (c Case) AnswerDue(answerTime uint64) (uint64, bool) {
	if c.Ending != Open || c.Order == nil || c.Court || c.Appeal == nil || c.Decision != nil {
		return 0, false
	}
	return max(c.AppealedAt, c.OrderedAt) + answerTime, true
}

// AnswerLate says whether the reviewer's time has passed with no answer. Anyone may then call
// release_unanswered.
func (c Case) AnswerLate(now, answerTime uint64) bool {
	due, running := c.AnswerDue(answerTime)
	return running && now >= due
}
