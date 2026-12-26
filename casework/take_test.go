package casework

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

// takeStand is a case whose holder has tokens, and a contract that may refuse.
type takeStand struct {
	*stand
	holding trustline.Holding
	says    error // what the contract answers when asked
	asked   int
}

func taking() *takeStand {
	return &takeStand{stand: open(), holding: trustline.Holding{Balance: 1000_0000000, Clawback: true}}
}

func (s *takeStand) Holding(context.Context, string) (trustline.Holding, error) {
	return s.holding, s.fail("holding")
}
func (s *takeStand) CheckClawback(context.Context, contract.Clawback) error {
	s.asked++
	return s.says
}
func (s *takeStand) Clawback(_ context.Context, _, _ string, _ uint64, n int64) error {
	err := s.call("clawback")
	if err == nil {
		s.c.Taken += n
		s.holding.Balance -= n
	}
	return err
}

func (s *takeStand) Config(context.Context) (contract.Config, error) {
	return contract.Config{Notice: 3600}, nil
}

func of(amount int64) contract.Clawback {
	return contract.Clawback{Officer: "GONE", Second: "GTWO", Case: about.Case, Amount: amount}
}

func TestLookingAtAClawbackSendsNothing(t *testing.T) {
	s := taking()
	now, err := CanTake(ctx, s, about.Holder, of(5), false)
	if err != nil || now.Holding != s.holding || now.Case.Holder != about.Holder || len(s.calls) != 0 || s.asked != 1 {
		t.Errorf("%+v, %v, calls %v", now, err, s.calls)
	}
}

func TestTakeReportsWhatIsLeft(t *testing.T) {
	s := taking()
	after, err := Take(ctx, s, s, about.Holder, of(400_0000000), false)
	if err != nil || after.Case.Taken != 400_0000000 || after.Holding.Balance != 600_0000000 {
		t.Errorf("%+v, %v", after, err)
	}
}

// A command run again after a timeout must not take the same amount twice.
func TestASecondTakingHasToBeAskedFor(t *testing.T) {
	s := taking()
	if _, err := Take(ctx, s, s, about.Holder, of(5), false); err != nil {
		t.Fatal(err)
	}
	_, err := Take(ctx, s, s, about.Holder, of(5), false)
	if !errors.Is(err, ErrTakenBefore) || !strings.Contains(err.Error(), "0.0000005") || len(s.calls) != 1 {
		t.Errorf("%v, calls %v", err, s.calls)
	}
	if after, err := Take(ctx, s, s, about.Holder, of(5), true); err != nil || after.Case.Taken != 10 {
		t.Errorf("with another: %+v, %v", after, err)
	}
}

func TestNothingIsTakenForTheWrongCaseOrWhenTheContractRefuses(t *testing.T) {
	for name, tt := range map[string]struct {
		spoil  func(*takeStand)
		holder string
		want   error
	}{
		"another holder": {func(*takeStand) {}, "GSOMEONE", ErrOtherHolder},
		"a closed case":  {func(s *takeStand) { s.c.Ending = contract.Released }, about.Holder, contract.ErrCaseClosed},
		"no order":       {func(s *takeStand) { s.says = contract.ErrNoOrder }, about.Holder, contract.ErrNoOrder},
		"notice":         {func(s *takeStand) { s.says = contract.ErrNoticeRunning }, about.Holder, contract.ErrNoticeRunning},
		"appeal":         {func(s *takeStand) { s.says = contract.ErrAppealPending }, about.Holder, contract.ErrAppealPending},
	} {
		s := taking()
		tt.spoil(s)
		if _, err := Take(ctx, s, s, tt.holder, of(5), false); !errors.Is(err, tt.want) || len(s.calls) != 0 {
			t.Errorf("%s: %v, calls %v", name, err, s.calls)
		}
	}
}

func TestATokenRefusalSaysWhy(t *testing.T) {
	for name, tt := range map[string]struct {
		holding trustline.Holding
		want    string
	}{
		"nothing held":     {trustline.Holding{}, "has none of the token"},
		"an old trustline": {trustline.Holding{Balance: 100}, "before the issuer switched clawback on"},
		"held by offers":   {trustline.Holding{Balance: 100, Offered: 60, Clawback: true}, "full revoke first"},
		"not that much":    {trustline.Holding{Balance: 40, Clawback: true}, "has only 0.0000040"},
		"unknown":          {trustline.Holding{Balance: 100, Clawback: true}, "did not say why"},
	} {
		s := taking()
		s.holding, s.says = tt.holding, contract.ErrTokenRefused
		_, err := Take(ctx, s, s, about.Holder, of(50), false)
		if !errors.Is(err, contract.ErrTokenRefused) || !strings.Contains(err.Error(), tt.want) || len(s.calls) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheNoticeRefusalSaysWhenItEnds(t *testing.T) {
	s := taking()
	s.c.OrderedAt, s.says = 1_800_000_000, contract.ErrNoticeRunning
	_, err := CanTake(ctx, s, about.Holder, of(5), false)
	if !errors.Is(err, contract.ErrNoticeRunning) || !strings.Contains(err.Error(), "it ends 15 January 2027 at 09:00:00 UTC") {
		t.Errorf("got %v", err)
	}
}

func TestAFailedTakingIsNotReportedAsDone(t *testing.T) {
	s := taking()
	s.refuses = errors.New("the network said no")
	if _, err := Take(ctx, s, s, about.Holder, of(5), false); err != s.refuses {
		t.Errorf("got %v", err)
	}
	for _, read := range []string{"case", "holding"} {
		s := taking()
		s.lost = read
		if _, err := Take(ctx, s, s, about.Holder, of(5), false); !errors.Is(err, ErrUnread) {
			t.Errorf("losing %s: %v", read, err)
		}
	}
}
