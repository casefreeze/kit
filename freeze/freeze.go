// Package freeze is a complete freeze: the case on the contract, then the issuer's full revoke, then
// a look at the result. The two steps need different keys, often held by different people, so either
// can be done alone.
package freeze

import (
	"context"
	"errors"
	"fmt"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

// Chain is what a freeze has to read.
type Chain interface {
	Trustline(ctx context.Context, holder string) (trustline.State, error)
	OpenCases(ctx context.Context, holder string) (uint32, error)
	// Deletable says whether the holder's trustline is empty, so that they can delete it.
	Deletable(ctx context.Context, holder string) (bool, error)
}

// Revoker sends the second step, with the issuer's key.
type Revoker interface {
	FullRevoke(ctx context.Context, holder string) error
}

// Request is one freeze to make. With an order, two officers sign and the case does not run out.
type Request struct {
	Officer, Second, Holder string
	Reason                  contract.Fingerprint
	Order                   *contract.Fingerprint
	Court                   bool
	// Another allows a further case on a holder who already has an open one. The contract takes it
	// only if one of the two is from a court.
	Another bool
}

// Result says what was done. Case is zero when no case was opened.
type Result struct {
	Case uint64
	// State is the holder's trustline afterwards.
	State trustline.State
	// Deletable says the trustline was empty, so the holder could delete it, and the freeze with it.
	Deletable bool
}

// Complete means that when it was last read, the holder's trustline was there, fully revoked and held something,
// so it could not be deleted; or the asset contract's flag for a holder that is a contract was off. It says
// nothing about tokens the holder placed elsewhere.
func (r Result) Complete() bool { return r.State == trustline.Revoked && !r.Deletable }

var (
	ErrNoTrustline = errors.New("the holder has no trustline for this token, so there is nothing to freeze")
	ErrAlreadyOpen = errors.New("the holder already has an open case; a second is possible only if one of the two is from a court, " +
		"and you have to say you mean it")
	ErrTrustlineGone = errors.New("the holder has deleted the trustline, so there is nothing to revoke; if they add it again, " +
		"the new one may not be frozen")
	ErrNoOpenCase = errors.New("the holder has no open case; revoking now would freeze them outside the rules")
	ErrDeletable  = errors.New("the holder is fully revoked, but their trustline is empty, so they can delete it, " +
		"and the freeze with it")
	// ErrUnread means the revoke went through and only the look afterwards failed.
	ErrUnread = errors.New("the revoke was sent and accepted, but the result could not be read")
)

// Run opens a case and, when revoker is given, sends the second step. A non-zero Result.Case with an
// error means the case is open but the rest failed.
func Run(ctx context.Context, chain Chain, officers contract.Freezer, revoker Revoker, req Request) (Result, error) {
	var none Result
	if (req.Order == nil) != (req.Second == "") {
		return none, errors.New("an order needs a second officer, and a second officer needs an order")
	}
	if req.Court && req.Order == nil {
		return none, errors.New("a court freeze needs the order")
	}
	// Looked at first so that nothing is sent for a mistake, such as running the command again
	// after a timeout.
	before, err := chain.Trustline(ctx, req.Holder)
	if err != nil {
		return none, err
	}
	if before == trustline.Missing {
		return none, ErrNoTrustline
	}
	open, err := chain.OpenCases(ctx, req.Holder)
	if err != nil {
		return none, err
	}
	if open > 0 && !req.Another {
		return none, ErrAlreadyOpen
	}

	var result Result
	if req.Order == nil {
		result.Case, err = officers.Freeze(ctx, req.Officer, req.Holder, req.Reason)
	} else {
		result.Case, err = officers.FreezeWithOrder(ctx, req.Officer, req.Second, req.Holder, req.Reason, *req.Order, req.Court)
	}
	if err != nil {
		return none, err
	}

	now, err := look(ctx, chain, req.Holder)
	if err != nil {
		return result, fmt.Errorf("the case is open, but the trustline could not be read: %w", err)
	}
	if revoker != nil && !now.Complete() {
		now, err = revokeAndCheck(ctx, chain, revoker, req.Holder, now)
		switch {
		case errors.Is(err, ErrUnread):
			err = fmt.Errorf("the case is open; %w", err)
		case err != nil:
			err = fmt.Errorf("the case is open, but the second step did not finish: %w", err)
		}
	}
	result.State, result.Deletable = now.State, now.Deletable
	return result, err
}

// Finish sends the second step alone, for a holder who has an open case. It reports whether there
// was anything to send.
func Finish(ctx context.Context, chain Chain, revoker Revoker, holder string) (sent bool, err error) {
	open, err := chain.OpenCases(ctx, holder)
	if err != nil {
		return false, err
	}
	if open == 0 {
		return false, ErrNoOpenCase
	}
	now, err := look(ctx, chain, holder)
	if err != nil {
		return false, err
	}
	if now.Complete() {
		return false, nil
	}
	if _, err := revokeAndCheck(ctx, chain, revoker, holder, now); err != nil {
		return false, err
	}
	return true, nil
}

// look reads how the holder's trustline stands.
func look(ctx context.Context, chain Chain, holder string) (Result, error) {
	var result Result
	var err error
	if result.State, err = chain.Trustline(ctx, holder); err != nil {
		return Result{}, err
	}
	if result.Deletable, err = chain.Deletable(ctx, holder); err != nil {
		return Result{}, err
	}
	return result, nil
}

// revokeAndCheck sends the second step to a holder who stands as given, and says how they stand after it. When
// that cannot be read, they are given back as they were.
func revokeAndCheck(ctx context.Context, chain Chain, revoker Revoker, holder string, before Result) (Result, error) {
	if before.State == trustline.Missing {
		return before, ErrTrustlineGone
	}
	if err := revoker.FullRevoke(ctx, holder); err != nil {
		return before, err
	}
	after, err := look(ctx, chain, holder)
	if err != nil {
		return before, fmt.Errorf("%w (%v)", ErrUnread, err)
	}
	if after.State != trustline.Revoked {
		return after, errors.New("the revoke was sent but the holder is still not fully frozen")
	}
	if after.Deletable {
		return after, ErrDeletable
	}
	return after, nil
}
