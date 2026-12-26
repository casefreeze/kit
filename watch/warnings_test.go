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
	appealed := contract.Case{Order: doc, Appeal: doc}
	answered := contract.Case{Order: doc, Appeal: doc, Decision: doc}

	for _, tt := range []struct {
		name  string
		c     contract.Case
		state trustline.State
		now   uint64
		want  []Warning
	}{
		{"complete freeze", ordered, trustline.Revoked, 500, nil},
		{"second step missing", ordered, trustline.Limited, 500, []Warning{Incomplete}},
		{"trustline deleted", ordered, trustline.Missing, 500, nil},
		{"holder can send", ordered, trustline.Authorized, 500, []Warning{Bypassed}},
		{"emergency still running", emergency, trustline.Revoked, 99, nil},
		{"emergency over", emergency, trustline.Revoked, 100, []Warning{Expired}},
		{"appeal unanswered", appealed, trustline.Revoked, 500, []Warning{AppealWaiting}},
		{"appeal answered", answered, trustline.Revoked, 500, nil},
		{"several at once", contract.Case{ExpiresAt: 100, Appeal: doc}, trustline.Limited, 200,
			[]Warning{Incomplete, Expired, AppealWaiting}},
		{"closed case", contract.Case{Ending: contract.Released, Appeal: doc}, trustline.Authorized, 500, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Check(tt.c, tt.state, tt.now); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
