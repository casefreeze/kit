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

// Hold is the issuer's word that it has stopped a holder for a reason of its own. Closing the
// holder's last case then leaves them stopped for the emergency window.
type Hold struct {
	Reason Fingerprint
	// Until is when the hold is over. Zero while a case is still open.
	Until uint64
}

// Over says whether the hold's time has passed, so that anyone may end it with release_held. now is
// the ledger's time.
func (h Hold) Over(now uint64) bool { return h.Until != 0 && now >= h.Until }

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
