package contract

import "testing"

func TestLapsed(t *testing.T) {
	order := &Fingerprint{1}
	for _, tt := range []struct {
		name string
		c    Case
		now  uint64
		want bool
	}{
		{"one second early", Case{ExpiresAt: 100}, 99, false},
		{"on time", Case{ExpiresAt: 100}, 100, true},
		{"with an order", Case{Order: order}, 100, false},
		{"already closed", Case{ExpiresAt: 100, Ending: Withdrawn}, 100, false},
	} {
		if got := tt.c.Lapsed(tt.now); got != tt.want {
			t.Errorf("%s: %v", tt.name, got)
		}
	}
}

func TestAnswerDue(t *testing.T) {
	some := &Fingerprint{1}
	waiting := Case{Order: some, OrderedAt: 100, Appeal: some, AppealedAt: 200}
	for _, tt := range []struct {
		name    string
		change  func(*Case)
		due     uint64
		running bool
	}{
		{"from the appeal", func(*Case) {}, 250, true},
		{"from the order when that came later", func(c *Case) { c.OrderedAt = 300 }, 350, true},
		{"no order", func(c *Case) { c.Order = nil }, 0, false},
		{"no appeal", func(c *Case) { c.Appeal = nil }, 0, false},
		{"a court order", func(c *Case) { c.Court = true }, 0, false},
		{"answered", func(c *Case) { c.Decision = some }, 0, false},
		{"closed", func(c *Case) { c.Ending = Released }, 0, false},
	} {
		c := waiting
		tt.change(&c)
		if due, running := c.AnswerDue(50); due != tt.due || running != tt.running {
			t.Errorf("%s: %d %v", tt.name, due, running)
		}
	}
	if waiting.AnswerLate(249, 50) || !waiting.AnswerLate(250, 50) {
		t.Error("late one second too early or too late")
	}
	if (Case{}).AnswerLate(1000, 50) {
		t.Error("late with no appeal")
	}
}
