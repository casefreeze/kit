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

// Freezer opens cases. It returns the new case's number.
type Freezer interface {
	Freeze(ctx context.Context, officer, holder string, reason Fingerprint) (uint64, error)
	FreezeWithOrder(ctx context.Context, officer, second, holder string, reason, order Fingerprint, court bool) (uint64, error)
}

// Writer changes cases. Each call needs the signatures named in the contract; signing is supplied
// by whoever builds the client, so this package never holds a key. Only Freezer is implemented.
type Writer interface {
	Freezer
	Confirm(ctx context.Context, officer string, id uint64, order Fingerprint, court bool) error
	ReleaseExpired(ctx context.Context, id uint64) error
	Withdraw(ctx context.Context, officer string, id uint64) error
	Release(ctx context.Context, officer, second string, id uint64) error
	Clawback(ctx context.Context, officer, second string, id uint64, amount int64) error
	KeepAlive(ctx context.Context, id uint64) error
	// Refreeze applies an open case again, after the holder re-created their trustline.
	Refreeze(ctx context.Context, officer string, id uint64) error
	// HandBack needs two officers and the reviewer, and no open case.
	HandBack(ctx context.Context, officer, second, newAdmin string) error
	Appeal(ctx context.Context, id uint64, appeal Fingerprint) error
	Decide(ctx context.Context, id uint64, upheld bool, decision Fingerprint) error
}
