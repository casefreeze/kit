package watch

import (
	"slices"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

func TestCheck(t *testing.T) {
	doc := &contract.Fingerprint{1}
	ordered := contract.Case{Order: doc}
	emergency := contract.Case{ExpiresAt: 100}
	answered := contract.Case{Order: doc, Appeal: doc, Decision: doc}
	waiting := contract.Case{Order: doc, Appeal: doc, AppealedAt: 450}
	court := contract.Case{Order: doc, Court: true, Appeal: doc}
	lateOrder := contract.Case{Order: doc, Appeal: doc, AppealedAt: 450, OrderedAt: 480}

	for _, tt := range []struct {
		name  string
		c     contract.Case
		state trustline.State
		now   uint64
		want  []Warning
	}{
		{"complete freeze", ordered, trustline.Revoked, 500, nil},
		{"second step missing", ordered, trustline.Limited, 500, []Warning{Incomplete}},
		{"trustline deleted", ordered, trustline.Missing, 500, []Warning{NoTrustline}},
		{"holder can send", ordered, trustline.Authorized, 500, []Warning{Bypassed}},
		{"emergency still running", emergency, trustline.Revoked, 99, nil},
		{"emergency over", emergency, trustline.Revoked, 100, []Warning{Expired}},
		{"appeal unanswered", waiting, trustline.Revoked, 549, []Warning{AppealWaiting}},
		{"answer overdue", waiting, trustline.Revoked, 550, []Warning{AnswerOverdue}},
		{"a court order is never overdue", court, trustline.Revoked, 500, []Warning{AppealWaiting}},
		{"order came after the appeal", lateOrder, trustline.Revoked, 579, []Warning{AppealWaiting}},
		{"time counted from the order", lateOrder, trustline.Revoked, 580, []Warning{AnswerOverdue}},
		{"appeal answered", answered, trustline.Revoked, 500, nil},
		{"several at once", contract.Case{ExpiresAt: 100, Appeal: doc}, trustline.Limited, 200,
			[]Warning{Incomplete, Expired, AppealWaiting}},
		{"closed case", contract.Case{Ending: contract.Released, Appeal: doc}, trustline.Authorized, 500, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Check(tt.c, tt.state, tt.now, 100); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
