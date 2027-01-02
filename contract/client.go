package contract

import "context"

// Reader is what anyone can ask, without a key.
type Reader interface {
	Config(ctx context.Context) (Config, error)
	Case(ctx context.Context, id uint64) (Case, error)
	// CaseCount is how many cases were ever opened. They are numbered from 1.
	CaseCount(ctx context.Context) (uint64, error)
	OpenCases(ctx context.Context, holder string) (uint32, error)
	Bypassed(ctx context.Context, holder string) (bool, error)
	// Held is the issuer's hold on a holder, and nil when there is none.
	Held(ctx context.Context, holder string) (*Hold, error)
}

// OrderedFreeze is a freeze that carries an order, so two officers have to agree to it.
type OrderedFreeze struct {
	Officer, Second, Holder string
	Reason, Order           Fingerprint
	Court                   bool
}

// Release is closing a case as released, which two officers have to agree to.
type Release struct {
	Officer, Second string
	Case            uint64
}

// HandBack is giving the token back to its issuer, which ends the contract's power over it. Two
// officers and the reviewer have to agree to it.
type HandBack struct {
	Officer, Second string
	// Issuer is the token's own issuer. The contract would take any address, and a wrong one could
	// never be undone, so the kit gives a token back to nobody else.
	Issuer string
}

// JointCall is a call that two officers have to agree to: an OrderedFreeze, a Release or a HandBack.
type JointCall interface {
	// Officers is who makes the call and who has to agree.
	Officers() (first, second string)
}

// Officers names the two officers of an ordered freeze.
func (f OrderedFreeze) Officers() (string, string) { return f.Officer, f.Second }

// Officers names the two officers of a release.
func (r Release) Officers() (string, string) { return r.Officer, r.Second }

// Officers names the two officers of a hand-back. The reviewer is the contract's own.
func (h HandBack) Officers() (string, string) { return h.Officer, h.Second }

// Confirmer attaches a second officer's order to an emergency case, so that it no longer runs out.
type Confirmer interface {
	Confirm(ctx context.Context, officer string, id uint64, order Fingerprint, court bool) error
}

// Releaser closes a case as released.
type Releaser interface {
	Release(ctx context.Context, officer, second string, id uint64) error
}

// HanderBack gives the token back to its issuer. No case may be open.
type HanderBack interface {
	HandBack(ctx context.Context, officer, second string) error
}

// Decider answers an appeal, as the reviewer.
type Decider interface {
	Decide(ctx context.Context, id uint64, upheld bool, decision Fingerprint) error
}

// Appealer asks the reviewer to look at a case, as its holder.
type Appealer interface {
	Appeal(ctx context.Context, id uint64, appeal Fingerprint) error
}

// LateReleaser lifts a freeze whose time ran out. Anyone may do it, so payer is whoever sends it and
// pays the network's fee.
type LateReleaser interface {
	// ReleaseExpired is for a case that got no order in time.
	ReleaseExpired(ctx context.Context, payer string, id uint64) error
	// ReleaseUnanswered is for an appeal the reviewer did not answer in time.
	ReleaseUnanswered(ctx context.Context, payer string, id uint64) error
}

// Holder records the issuer's hold on a holder who is under a case. Only the token's issuer may.
type Holder interface {
	Hold(ctx context.Context, issuer, holder string, reason Fingerprint) error
}

// HoldReleaser ends a hold whose time is over, which unfreezes the holder. Anyone may do it.
type HoldReleaser interface {
	ReleaseHeld(ctx context.Context, payer, holder string) error
}

// Freezer opens cases. It returns the new case's number.
type Freezer interface {
	Freeze(ctx context.Context, officer, holder string, reason Fingerprint) (uint64, error)
	FreezeWithOrder(ctx context.Context, officer, second, holder string, reason, order Fingerprint, court bool) (uint64, error)
}

// Writer changes cases. Each call needs the signatures named in the contract; signing is supplied
// by whoever builds the client, so this package never holds a key. Freezer, Confirmer, Releaser,
// Decider, Appealer, LateReleaser, HanderBack, Holder and HoldReleaser are implemented.
type Writer interface {
	Freezer
	Confirmer
	Releaser
	Decider
	Appealer
	LateReleaser
	HanderBack
	Holder
	HoldReleaser
	Withdraw(ctx context.Context, officer string, id uint64) error
	KeepAlive(ctx context.Context, id uint64) error
	// Refreeze applies an open case again, after the holder re-created their trustline.
	Refreeze(ctx context.Context, officer string, id uint64) error
}
