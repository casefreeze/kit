// Package trustline describes how far a holder is allowed to use the token.
package trustline

// State is what the holder's authorization flags add up to.
type State int

const (
	// Authorized: the holder can send, receive and trade.
	Authorized State = iota
	// Limited: the holder cannot send, but offers they already made can still be taken, and pooled tokens bought.
	// A freeze through the asset contract leaves this state.
	Limited
	// Revoked: frozen completely. A full revoke by the issuer's key leaves this state.
	Revoked
	// Missing: there is no trustline. A frozen holder with no balance can cause this by deleting it, and can
	// add a new one, which is not frozen unless the issuer approves new trustlines.
	Missing
)
