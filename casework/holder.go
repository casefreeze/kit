package casework

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

// What a holder can do: see how they stand, appeal, and be released when the time has run out.

// HolderChain is what has to be read to say how a holder stands.
type HolderChain interface {
	Chain
	Config(ctx context.Context) (contract.Config, error)
	CaseCount(ctx context.Context) (uint64, error)
	LedgerTime(ctx context.Context) (uint64, error)
}

// Standing is how a holder stands: what their trustline allows, and every open case about them.
type Standing struct {
	State  trustline.State
	Config contract.Config
	// Now is the ledger's time when this was read.
	Now uint64
	// Open is the holder's open cases, the newest first.
	Open []Numbered
	// Held is the issuer's hold on the holder, and nil when there is none.
	Held *contract.Hold
}

// Numbered is a case and its number.
type Numbered struct {
	ID   uint64
	Case contract.Case
}

// ErrMoved means the cases changed while they were being read.
var ErrMoved = errors.New("the holder's cases changed while they were being read; try again")

// Stand finds the holder's open cases. The contract keeps only how many there are, so this reads
// from the newest case back until it has them all.
func Stand(ctx context.Context, chain HolderChain, holder string) (Standing, error) {
	var none, s Standing
	open, err := chain.OpenCases(ctx, holder)
	if err != nil {
		return none, err
	}
	count, err := chain.CaseCount(ctx)
	if err != nil {
		return none, err
	}
	for id := count; id > 0 && len(s.Open) < int(open); id-- {
		c, err := chain.Case(ctx, id)
		if err != nil {
			return none, fmt.Errorf("case %d: %w", id, err)
		}
		if c.Holder == holder && c.Ending == contract.Open {
			s.Open = append(s.Open, Numbered{ID: id, Case: c})
		}
	}
	if len(s.Open) != int(open) {
		return none, ErrMoved
	}
	if s.Held, err = chain.Held(ctx, holder); err != nil {
		return none, err
	}
	if s.State, err = chain.Trustline(ctx, holder); err != nil {
		return none, err
	}
	if s.Config, err = chain.Config(ctx); err != nil {
		return none, err
	}
	if s.Now, err = chain.LedgerTime(ctx); err != nil {
		return none, err
	}
	return s, nil
}

// Appeal asks the reviewer to look at a case, as its holder.
func Appeal(ctx context.Context, chain Chain, holder contract.Appealer, target Target, appeal contract.Fingerprint) error {
	c, err := Find(ctx, chain, target)
	if err != nil {
		return err
	}
	if c.Appeal != nil {
		return contract.ErrAlreadyAppealed
	}
	return holder.Appeal(ctx, target.Case, appeal)
}

// ErrNotLate means no time has run out on a case, so only the officers or the reviewer can end it.
var ErrNotLate = errors.New("nobody is late on this case")

// ReleaseLate lifts a freeze whose time ran out: no order came, or the appeal got no answer. payer
// sends it, and can be anyone.
func ReleaseLate(ctx context.Context, chain HolderChain, anyone contract.LateReleaser, payer string, target Target) (After, error) {
	c, err := Find(ctx, chain, target)
	if err != nil {
		return After{}, err
	}
	config, err := chain.Config(ctx)
	if err != nil {
		return After{}, err
	}
	now, err := chain.LedgerTime(ctx)
	if err != nil {
		return After{}, err
	}
	release := anyone.ReleaseExpired
	switch {
	case c.Lapsed(now):
	case c.AnswerLate(now, config.AnswerTime):
		release = anyone.ReleaseUnanswered
	default:
		return After{}, fmt.Errorf("%w: %s", ErrNotLate, whyNotLate(c, config.AnswerTime))
	}
	if err := release(ctx, payer, target.Case); err != nil {
		return After{}, err
	}
	return look(ctx, chain, target)
}

// ErrHoldRunning means the issuer's hold on a holder has not ended.
var ErrHoldRunning = errors.New("the issuer's hold is still running")

// ReleaseHeld ends a hold whose time is over, which unfreezes the holder. payer sends it, and can be
// anyone. It returns how the holder's trustline stands afterwards.
func ReleaseHeld(ctx context.Context, chain HolderChain, anyone contract.HoldReleaser, payer, holder string) (trustline.State, error) {
	var none trustline.State
	held, err := chain.Held(ctx, holder)
	if err != nil {
		return none, err
	}
	if held == nil {
		return none, contract.ErrNoHold
	}
	open, err := chain.OpenCases(ctx, holder)
	if err != nil {
		return none, err
	}
	if open > 0 {
		return none, fmt.Errorf("%w: a hold cannot end while a case is open", contract.ErrCasesOpen)
	}
	now, err := chain.LedgerTime(ctx)
	if err != nil {
		return none, err
	}
	if !held.Over(now) {
		return none, fmt.Errorf("%w: it runs until %s", ErrHoldRunning, Date(held.Until))
	}
	if err := anyone.ReleaseHeld(ctx, payer, holder); err != nil {
		return none, err
	}
	state, err := chain.Trustline(ctx, holder)
	if err != nil {
		return none, fmt.Errorf("%w (%v)", ErrUnread, err)
	}
	return state, nil
}

func whyNotLate(c contract.Case, answerTime uint64) string {
	due, running := c.AnswerDue(answerTime)
	switch {
	case running:
		return "the reviewer has until " + Date(due) + " to answer the appeal"
	case c.Order == nil:
		return "the officers have until " + Date(c.ExpiresAt) + " to attach an order"
	case c.Court:
		return "the order is from a court, so only two officers can release the holder"
	case c.Appeal == nil:
		return "the holder has not appealed, so the reviewer has nothing to answer"
	default:
		return "the reviewer has answered the appeal, so only two officers can release the holder"
	}
}

// Date writes a ledger time for people.
func Date(seconds uint64) string {
	return time.Unix(int64(seconds), 0).UTC().Format("2 January 2006 at 15:04:05 UTC")
}
