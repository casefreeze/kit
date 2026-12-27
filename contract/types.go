// Package contract describes the case rules contract: its data and its calls.
// It mirrors contracts/freeze/src/types.rs. Change both together.
package contract

// Fingerprint is the hash of a document. The document itself never goes on chain.
type Fingerprint [32]byte

// Config is how one deployment was set up.
type Config struct {
	Token    string
	Officers []string
	Reviewer string
	// EmergencyWindow is how many seconds a freeze lasts without an order.
	EmergencyWindow uint64
	// Cooldown is how many seconds after the window one officer must wait to freeze again.
	Cooldown uint64
	// Notice is how many seconds after an order before tokens can be taken back.
	Notice uint64
	// AnswerTime is how many seconds the reviewer has to answer an appeal.
	AnswerTime uint64
}

// Ending says how a case ended.
type Ending uint32

const (
	Open Ending = iota
	Expired
	Withdrawn
	Released
	AppealAccepted
	// Unanswered means the reviewer did not answer the appeal in time.
	Unanswered
)

// Case is one freeze and everything that happened to it.
type Case struct {
	Holder   string
	OpenedBy string
	Reason   Fingerprint
	// Order is nil until a second officer attaches one.
	Order *Fingerprint
	// Court marks an order from a court or agency.
	Court bool
	// OrderedAt is zero while the case has no order.
	OrderedAt uint64
	// Taken is the total taken back, in the token's smallest unit. The contract holds it as i128;
	// classic Stellar amounts fit in int64.
	Taken int64
	// ExpiresAt is zero once the case has an order.
	ExpiresAt uint64
	Appeal    *Fingerprint
	Decision  *Fingerprint
	Ending    Ending
	// Ledger times. Zero until it happens.
	OpenedAt   uint64
	AppealedAt uint64
	ClosedAt   uint64
}
