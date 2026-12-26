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

// Clawback is taking tokens back under an ordered case, which two officers have to agree to.
type Clawback struct {
	Officer, Second string
	Case            uint64
	// Amount is in the token's smallest unit.
	Amount int64
}

// JointCall is a call that two officers have to agree to: an OrderedFreeze, a Release or a Clawback.
type JointCall interface {
	// Officers is who makes the call and who has to agree.
	Officers() (first, second string)
}

// Officers names the two officers of an ordered freeze.
func (f OrderedFreeze) Officers() (string, string) { return f.Officer, f.Second }

// Officers names the two officers of a release.
func (r Release) Officers() (string, string) { return r.Officer, r.Second }

// Officers names the two officers of a clawback.
func (c Clawback) Officers() (string, string) { return c.Officer, c.Second }

// Taker takes tokens back from a holder under an ordered case.
type Taker interface {
	Clawback(ctx context.Context, officer, second string, id uint64, amount int64) error
}

// Confirmer attaches a second officer's order to an emergency case, so that it no longer runs out.
type Confirmer interface {
	Confirm(ctx context.Context, officer string, id uint64, order Fingerprint, court bool) error
}

// Releaser closes a case as released.
type Releaser interface {
	Release(ctx context.Context, officer, second string, id uint64) error
}

// Decider answers an appeal, as the reviewer.
type Decider interface {
	Decide(ctx context.Context, id uint64, upheld bool, decision Fingerprint) error
}

// Freezer opens cases. It returns the new case's number.
type Freezer interface {
	Freeze(ctx context.Context, officer, holder string, reason Fingerprint) (uint64, error)
	FreezeWithOrder(ctx context.Context, officer, second, holder string, reason, order Fingerprint, court bool) (uint64, error)
}

// Writer changes cases. Each call needs the signatures named in the contract; signing is supplied
// by whoever builds the client, so this package never holds a key. Freezer, Confirmer, Releaser,
// Taker and Decider are implemented.
type Writer interface {
	Freezer
	Confirmer
	Releaser
	Decider
	Taker
	ReleaseExpired(ctx context.Context, id uint64) error
	Withdraw(ctx context.Context, officer string, id uint64) error
	KeepAlive(ctx context.Context, id uint64) error
	// Refreeze applies an open case again, after the holder re-created their trustline.
	Refreeze(ctx context.Context, officer string, id uint64) error
	// HandBack needs two officers and the reviewer, and no open case.
	HandBack(ctx context.Context, officer, second, newAdmin string) error
	Appeal(ctx context.Context, id uint64, appeal Fingerprint) error
}
