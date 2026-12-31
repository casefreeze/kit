package casework

import (
	"testing"

	"github.com/casefreeze/kit/contract"
)

func TestWhatHappensNextToACase(t *testing.T) {
	document := &contract.Fingerprint{1}
	// Opened with 200 to get an order; the reviewer has 100 to answer.
	emergency := contract.Case{ExpiresAt: 200}
	ordered := contract.Case{ExpiresAt: 200, Order: document, OrderedAt: 150}
	appealed := ordered
	appealed.Appeal, appealed.AppealedAt = document, 160
	early := emergency
	early.Appeal, early.AppealedAt = document, 110
	court := ordered
	court.Court = true
	answered := appealed
	answered.Decision = document

	for _, tt := range []struct {
		name   string
		c      contract.Case
		now    uint64
		step   Step
		by     uint64
		appeal bool
	}{
		{"waiting for an order", emergency, 199, OrderPending, 200, true},
		{"no order came", emergency, 200, TimeRanOut, 0, false},
		{"appealed before any order", early, 150, OrderPending, 200, false},
		{"ordered", ordered, 500, Ordered, 0, true},
		{"the reviewer's time is running", appealed, 259, AnswerPending, 260, false},
		{"no answer came", appealed, 260, TimeRanOut, 0, false},
		{"a court order", court, 500, CourtOrder, 0, true},
		{"answered and still open", answered, 500, Answered, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.c.Ending = contract.Open
			step, by := Next(tt.c, 100, tt.now)
			if step != tt.step || by != tt.by {
				t.Errorf("got step %d by %d, want %d by %d", step, by, tt.step, tt.by)
			}
			if got := CanAppeal(tt.c, tt.now); got != tt.appeal {
				t.Errorf("can appeal: %v, want %v", got, tt.appeal)
			}
		})
	}
}

func TestNothingHappensNextToAClosedCase(t *testing.T) {
	closed := contract.Case{Ending: contract.Released, ExpiresAt: 200}
	if step, by := Next(closed, 100, 500); step != Closed || by != 0 || CanAppeal(closed, 100) {
		t.Errorf("got step %d by %d", step, by)
	}
}
