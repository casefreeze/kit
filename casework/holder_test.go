package casework

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

// book is a contract with several cases, numbered from 1.
type book struct {
	cases  []contract.Case
	open   uint32
	read   []uint64
	calls  []string
	failOn string
}

var errRead = errors.New("read failed")

func (b *book) fail(read string) error {
	if b.failOn == read {
		return errRead
	}
	return nil
}
func (b *book) Case(_ context.Context, id uint64) (contract.Case, error) {
	b.read = append(b.read, id)
	return b.cases[id-1], b.fail("case")
}
func (b *book) OpenCases(context.Context, string) (uint32, error) { return b.open, b.fail("open") }
func (b *book) CaseCount(context.Context) (uint64, error) {
	return uint64(len(b.cases)), b.fail("count")
}
func (b *book) Held(context.Context, string) (*contract.Hold, error) {
	return nil, b.fail("held")
}
func (b *book) Trustline(context.Context, string) (trustline.State, error) {
	return trustline.Revoked, b.fail("trustline")
}
func (b *book) Deletable(context.Context, string) (bool, error) { return false, nil }
func (b *book) Config(context.Context) (contract.Config, error) {
	return contract.Config{AnswerTime: 100}, b.fail("config")
}
func (b *book) LedgerTime(context.Context) (uint64, error) { return 500, b.fail("time") }
func (b *book) Appeal(context.Context, uint64, contract.Fingerprint) error {
	b.calls = append(b.calls, "appeal")
	return nil
}
func (b *book) ReleaseExpired(_ context.Context, payer string, _ uint64) error {
	b.calls = append(b.calls, "expired by "+payer)
	b.cases[0].Ending = contract.Expired
	return nil
}
func (b *book) ReleaseUnanswered(_ context.Context, payer string, _ uint64) error {
	b.calls = append(b.calls, "unanswered by "+payer)
	b.cases[0].Ending = contract.Unanswered
	return nil
}

func caseOf(holder string, ending contract.Ending) contract.Case {
	return contract.Case{Holder: holder, Ending: ending}
}

func TestStandFindsTheHoldersOpenCasesAndStops(t *testing.T) {
	b := &book{open: 2, cases: []contract.Case{
		caseOf("me", contract.Released), caseOf("me", contract.Open), caseOf("other", contract.Open),
		caseOf("me", contract.Open), caseOf("me", contract.Expired), caseOf("other", contract.Open),
	}}
	s, err := Stand(ctx, b, "me")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Open) != 2 || s.Open[0].ID != 4 || s.Open[1].ID != 2 || s.State != trustline.Revoked ||
		s.Now != 500 || s.Config.AnswerTime != 100 {
		t.Errorf("got %+v", s)
	}
	// Case 1 is older than the last open one, so there was no need to read it.
	if !slices.Equal(b.read, []uint64{6, 5, 4, 3, 2}) {
		t.Errorf("read cases %v", b.read)
	}
}

func TestStandReadsNoCaseWhenNoneIsOpen(t *testing.T) {
	b := &book{cases: []contract.Case{caseOf("me", contract.Released)}}
	if s, err := Stand(ctx, b, "me"); err != nil || len(s.Open) != 0 || len(b.read) != 0 {
		t.Errorf("got %+v, %v after reading %v", s, err, b.read)
	}
}

// A holder must never be told less than there is.
func TestStandFailsWhenItCannotFindOrReadEverything(t *testing.T) {
	b := &book{open: 2, cases: []contract.Case{caseOf("me", contract.Open)}}
	if _, err := Stand(ctx, b, "me"); !errors.Is(err, ErrMoved) {
		t.Errorf("one case missing: %v", err)
	}
	for _, read := range []string{"open", "count", "case", "held", "trustline", "config", "time"} {
		b := &book{open: 1, cases: []contract.Case{caseOf("me", contract.Open)}, failOn: read}
		if _, err := Stand(ctx, b, "me"); !errors.Is(err, errRead) {
			t.Errorf("lost %s: %v", read, err)
		}
	}
}

func TestAppeal(t *testing.T) {
	appealed := caseOf("me", contract.Open)
	appealed.Appeal = &order
	for _, tt := range []struct {
		name string
		c    contract.Case
		want error
	}{
		{"an open case", caseOf("me", contract.Open), nil},
		{"someone else's case", caseOf("other", contract.Open), ErrOtherHolder},
		{"a closed case", caseOf("me", contract.Released), contract.ErrCaseClosed},
		{"a second appeal", appealed, contract.ErrAlreadyAppealed},
	} {
		b := &book{cases: []contract.Case{tt.c}}
		err := Appeal(ctx, b, b, Target{Case: 1, Holder: "me"}, reason)
		if !errors.Is(err, tt.want) || (len(b.calls) == 1) != (tt.want == nil) {
			t.Errorf("%s: %v after %v", tt.name, err, b.calls)
		}
	}
}

func TestReleaseLate(t *testing.T) {
	some := &contract.Fingerprint{7}
	for _, tt := range []struct {
		name string
		c    contract.Case
		sent string
		why  string
	}{
		{"no order in time", contract.Case{ExpiresAt: 500}, "expired by payer", ""},
		{"still time for an order", contract.Case{ExpiresAt: 501}, "", "the officers have until 1 January 1970 at 00:08:21 UTC"},
		{"no answer in time", contract.Case{Order: some, Appeal: some, AppealedAt: 400}, "unanswered by payer", ""},
		{"still time to answer", contract.Case{Order: some, Appeal: some, AppealedAt: 401}, "", "the reviewer has until 1 January 1970 at 00:08:21 UTC"},
		{"a court order", contract.Case{Order: some, Appeal: some, Court: true}, "", "from a court"},
		{"no appeal", contract.Case{Order: some}, "", "has not appealed"},
		{"answered", contract.Case{Order: some, Appeal: some, Decision: some}, "", "has answered"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.c.Holder = "me"
			b := &book{cases: []contract.Case{tt.c}}
			after, err := ReleaseLate(ctx, b, b, "payer", Target{Case: 1, Holder: "me"})
			if tt.sent != "" {
				if err != nil || !after.Closed || !slices.Equal(b.calls, []string{tt.sent}) {
					t.Errorf("got %+v, %v after %v", after, err, b.calls)
				}
				return
			}
			if !errors.Is(err, ErrNotLate) || !strings.Contains(err.Error(), tt.why) || len(b.calls) != 0 {
				t.Errorf("got %v after %v", err, b.calls)
			}
		})
	}
	b := &book{cases: []contract.Case{{Holder: "other", ExpiresAt: 1}}}
	if _, err := ReleaseLate(ctx, b, b, "payer", Target{Case: 1, Holder: "me"}); !errors.Is(err, ErrOtherHolder) || len(b.calls) != 0 {
		t.Errorf("someone else's case: %v after %v", err, b.calls)
	}
}
