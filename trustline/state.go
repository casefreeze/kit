// Package trustline describes how far a holder is allowed to use the token.
package trustline

// State is what the holder's authorization flags add up to.
type State int

const (
	// Authorized: the holder can send, receive and trade.
	Authorized State = iota
	// Limited: the holder cannot send, but offers they already made can still be taken.
	// A freeze through the asset contract leaves this state.
	Limited
	// Revoked: frozen completely. A full revoke by the issuer's key leaves this state.
	Revoked
	// Missing: there is no trustline, so the holder has nothing to use. A frozen holder with no
	// balance can cause this by deleting it.
	Missing
)

// Holding is what a holder has of the token, in its smallest unit.
type Holding struct {
	Balance int64
	// Offered is the part held by the holder's open offers, which cannot be taken while they stand.
	Offered int64
	// Clawback says the holder's trustline lets the issuer take tokens back.
	Clawback bool
}
