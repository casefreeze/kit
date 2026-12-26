package casework

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
	"github.com/stellar/go-stellar-sdk/amount"
)

// TakeChain is what has to be read to take tokens back.
type TakeChain interface {
	Chain
	Holding(ctx context.Context, holder string) (trustline.Holding, error)
	// CheckClawback asks the contract whether it would allow this, without sending anything.
	CheckClawback(ctx context.Context, call contract.Clawback) error
	// Config is read for the length of the notice period.
	Config(ctx context.Context) (contract.Config, error)
}

// Taking is a case and what its holder has, before or after tokens are taken.
type Taking struct {
	Case    contract.Case
	Holding trustline.Holding
}

// ErrTakenBefore stops a command that is run again, for example after a timeout, from taking twice.
var ErrTakenBefore = errors.New("tokens have already been taken under this case; to take more, add --another")

// CanTake returns how things stand when the tokens can be taken, and says why when they cannot.
// The rules are the contract's: it is asked, and nothing is sent.
func CanTake(ctx context.Context, chain TakeChain, holder string, call contract.Clawback, another bool) (Taking, error) {
	var none Taking
	c, err := Find(ctx, chain, Target{Case: call.Case, Holder: holder})
	if err != nil {
		return none, err
	}
	if c.Taken > 0 && !another {
		return none, fmt.Errorf("%w (taken so far: %s)", ErrTakenBefore, amount.StringFromInt64(c.Taken))
	}
	holding, err := chain.Holding(ctx, holder)
	if err != nil {
		return none, err
	}
	err = chain.CheckClawback(ctx, call)
	if errors.Is(err, contract.ErrTokenRefused) {
		return none, fmt.Errorf("%w: %s", err, whyRefused(holding, call.Amount))
	}
	if errors.Is(err, contract.ErrNoticeRunning) {
		// The refusal stands whether or not the end can be worked out.
		if config, read := chain.Config(ctx); read == nil {
			ends := time.Unix(int64(c.OrderedAt+config.Notice), 0).UTC()
			return none, fmt.Errorf("%w: it ends %s", err, ends.Format("2 January 2006 at 15:04:05 UTC"))
		}
	}
	if err != nil {
		return none, err
	}
	return Taking{Case: c, Holding: holding}, nil
}

// whyRefused says what the token's one refusal means for this holder.
func whyRefused(held trustline.Holding, wanted int64) string {
	balance := amount.StringFromInt64(held.Balance)
	switch {
	case held.Balance == 0:
		return "the holder has none of the token"
	case !held.Clawback:
		return "nothing can be taken from this holder, who trusted the token before the issuer switched clawback on"
	case wanted > held.Balance-held.Offered && held.Offered > 0:
		return fmt.Sprintf("the holder has %s, of which %s is held by open offers; the issuer's key has to send a full revoke first",
			balance, amount.StringFromInt64(held.Offered))
	case wanted > held.Balance:
		return fmt.Sprintf("the holder has only %s", balance)
	default:
		return "the token did not say why"
	}
}

// Take takes tokens back on two officers' word, and looks at what is left.
func Take(ctx context.Context, chain TakeChain, officers contract.Taker, holder string, call contract.Clawback,
	another bool) (Taking, error) {
	var after Taking
	if _, err := CanTake(ctx, chain, holder, call, another); err != nil {
		return after, err
	}
	if err := officers.Clawback(ctx, call.Officer, call.Second, call.Case, call.Amount); err != nil {
		return after, err
	}
	unread := func(err error) (Taking, error) { return Taking{}, fmt.Errorf("%w (%v)", ErrUnread, err) }
	var err error
	if after.Case, err = chain.Case(ctx, call.Case); err != nil {
		return unread(err)
	}
	if after.Holding, err = chain.Holding(ctx, holder); err != nil {
		return unread(err)
	}
	return after, nil
}
