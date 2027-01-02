// Package casework is what can be done to a case after it is opened: confirm, release and decide,
// and what its holder can see and do.
//
// Each names the holder as well as the case number, so that a mistyped number cannot act on someone
// else, and each looks at the holder again afterwards.
package casework

import (
	"context"
	"errors"
	"fmt"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

// Chain is what has to be read before and after.
type Chain interface {
	Case(ctx context.Context, id uint64) (contract.Case, error)
	OpenCases(ctx context.Context, holder string) (uint32, error)
	Held(ctx context.Context, holder string) (*contract.Hold, error)
	Trustline(ctx context.Context, holder string) (trustline.State, error)
	// Deletable says whether the holder's trustline is empty, so that they can delete it.
	Deletable(ctx context.Context, holder string) (bool, error)
}

// Target is a case, and the holder the caller believes it is about.
type Target struct {
	Case   uint64
	Holder string
}

// After is how things stand once a call has gone through.
type After struct {
	// Closed says the case is now closed.
	Closed bool
	// Open is how many open cases the holder still has.
	Open uint32
	// Held is the issuer's hold on the holder, and nil when there is none.
	Held *contract.Hold
	// State is the holder's trustline.
	State trustline.State
	// Deletable says the trustline is empty, so the holder could delete it, and any freeze with it.
	Deletable bool
}

var (
	ErrOtherHolder = errors.New("the case is about another holder")
	ErrOtherReason = errors.New("this is not the reason document recorded for the case")
	// ErrUnread means the call went through and only the look afterwards failed.
	ErrUnread = errors.New("it was done, but the result could not be read; check with watch")
)

// Find returns the case when it is open and about the holder named.
func Find(ctx context.Context, chain Chain, target Target) (contract.Case, error) {
	var none contract.Case
	c, err := chain.Case(ctx, target.Case)
	if err != nil {
		return none, err
	}
	if c.Holder != target.Holder {
		return none, fmt.Errorf("%w: case %d is about %s", ErrOtherHolder, target.Case, c.Holder)
	}
	if c.Ending != contract.Open {
		return none, contract.ErrCaseClosed
	}
	return c, nil
}

// Confirm attaches an order, as a second officer who holds the same reason document.
func Confirm(ctx context.Context, chain Chain, officers contract.Confirmer, officer string, target Target,
	reason, order contract.Fingerprint, court bool) (After, error) {
	c, err := Find(ctx, chain, target)
	if err != nil {
		return After{}, err
	}
	if c.Reason != reason {
		return After{}, ErrOtherReason
	}
	if err := officers.Confirm(ctx, officer, target.Case, order, court); err != nil {
		return After{}, err
	}
	return look(ctx, chain, target)
}

// Release closes a case on two officers' word.
func Release(ctx context.Context, chain Chain, officers contract.Releaser, officer, second string, target Target) (After, error) {
	if _, err := Find(ctx, chain, target); err != nil {
		return After{}, err
	}
	if err := officers.Release(ctx, officer, second, target.Case); err != nil {
		return After{}, err
	}
	return look(ctx, chain, target)
}

// Decide answers the holder's appeal. upheld means the freeze was right.
func Decide(ctx context.Context, chain Chain, reviewer contract.Decider, target Target, upheld bool,
	decision contract.Fingerprint) (After, error) {
	if _, err := Find(ctx, chain, target); err != nil {
		return After{}, err
	}
	if err := reviewer.Decide(ctx, target.Case, upheld, decision); err != nil {
		return After{}, err
	}
	return look(ctx, chain, target)
}

func look(ctx context.Context, chain Chain, target Target) (After, error) {
	var after After
	unread := func(err error) (After, error) { return After{}, fmt.Errorf("%w (%v)", ErrUnread, err) }
	c, err := chain.Case(ctx, target.Case)
	if err != nil {
		return unread(err)
	}
	after.Closed = c.Ending != contract.Open
	if after.Open, err = chain.OpenCases(ctx, target.Holder); err != nil {
		return unread(err)
	}
	if after.Held, err = chain.Held(ctx, target.Holder); err != nil {
		return unread(err)
	}
	if after.State, err = chain.Trustline(ctx, target.Holder); err != nil {
		return unread(err)
	}
	if after.Deletable, err = chain.Deletable(ctx, target.Holder); err != nil {
		return unread(err)
	}
	return after, nil
}
