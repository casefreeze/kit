package casework

import (
	"context"
	"errors"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

var (
	ctx    = context.Background()
	reason = contract.Fingerprint{1}
	order  = contract.Fingerprint{2}
	about  = Target{Case: 3, Holder: "GHOLDER"}
)

// stand is a contract with one case. It records the calls made and can fail any read after them.
type stand struct {
	c       contract.Case
	calls   []string
	refuses error
	lost    string // the read that fails once a call has gone through
	empty   bool   // the holder's trustline holds nothing
}

func open() *stand {
	return &stand{c: contract.Case{Holder: about.Holder, Reason: reason}}
}

func (s *stand) fail(read string) error {
	if s.lost == read && len(s.calls) > 0 {
		return errors.New("lost")
	}
	return nil
}
func (s *stand) Case(context.Context, uint64) (contract.Case, error) { return s.c, s.fail("case") }
func (s *stand) OpenCases(context.Context, string) (uint32, error) {
	return 2, s.fail("open")
}
func (s *stand) Held(context.Context, string) (*contract.Hold, error) {
	return nil, s.fail("held")
}
func (s *stand) Trustline(context.Context, string) (trustline.State, error) {
	return trustline.Revoked, s.fail("trustline")
}
func (s *stand) Deletable(context.Context, string) (bool, error) {
	return s.empty, s.fail("deletable")
}
func (s *stand) call(name string) error {
	if s.refuses != nil {
		return s.refuses
	}
	s.calls = append(s.calls, name)
	if name == "release" {
		s.c.Ending = contract.Released
	}
	return nil
}
func (s *stand) Confirm(context.Context, string, uint64, contract.Fingerprint, bool) error {
	return s.call("confirm")
}
func (s *stand) Release(context.Context, string, string, uint64) error { return s.call("release") }
func (s *stand) Decide(context.Context, uint64, bool, contract.Fingerprint) error {
	return s.call("decide")
}

var actions = map[string]func(*stand, Target) (After, error){
	"confirm": func(s *stand, t Target) (After, error) {
		return Confirm(ctx, s, s, "GTWO", t, reason, order, false)
	},
	"release": func(s *stand, t Target) (After, error) { return Release(ctx, s, s, "GONE", "GTWO", t) },
	"decide":  func(s *stand, t Target) (After, error) { return Decide(ctx, s, s, t, true, order) },
}

func TestEachActionReportsHowThingsStand(t *testing.T) {
	for name, act := range actions {
		s := open()
		after, err := act(s, about)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := After{Closed: name == "release", Open: 2, State: trustline.Revoked}
		if after != want || len(s.calls) != 1 || s.calls[0] != name {
			t.Errorf("%s: got %+v after %v", name, after, s.calls)
		}
	}
}

func TestAnEmptyLineIsReportedAfterAnAction(t *testing.T) {
	for name, act := range actions {
		s := open()
		s.empty = true
		if after, err := act(s, about); err != nil || !after.Deletable {
			t.Errorf("%s: %+v, %v", name, after, err)
		}
	}
}

func TestNothingIsSentForTheWrongCase(t *testing.T) {
	for name, act := range actions {
		s := open()
		if _, err := act(s, Target{Case: 3, Holder: "GSOMEONE"}); !errors.Is(err, ErrOtherHolder) {
			t.Errorf("%s about another holder: %v", name, err)
		}
		closed := open()
		closed.c.Ending = contract.Expired
		if _, err := act(closed, about); !errors.Is(err, contract.ErrCaseClosed) {
			t.Errorf("%s on a closed case: %v", name, err)
		}
		if len(s.calls)+len(closed.calls) != 0 {
			t.Errorf("%s was sent", name)
		}
	}
}

func TestConfirmNeedsTheSameReasonDocument(t *testing.T) {
	s := open()
	_, err := Confirm(ctx, s, s, "GTWO", about, contract.Fingerprint{9}, order, false)
	if !errors.Is(err, ErrOtherReason) || len(s.calls) != 0 {
		t.Errorf("got %v after %v", err, s.calls)
	}
}

func TestARefusalIsPassedOn(t *testing.T) {
	for name, act := range actions {
		s := open()
		s.refuses = contract.ErrNotAnOfficer
		if _, err := act(s, about); !errors.Is(err, contract.ErrNotAnOfficer) || errors.Is(err, ErrUnread) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Once the call has gone through, a failed read must not look like a failed call.
func TestAFailedLookAfterwardsSaysItWasDone(t *testing.T) {
	for _, read := range []string{"case", "open", "held", "trustline", "deletable"} {
		for name, act := range actions {
			s := open()
			s.lost = read
			if _, err := act(s, about); !errors.Is(err, ErrUnread) {
				t.Errorf("%s, lost %s: %v", name, read, err)
			}
		}
	}
}
