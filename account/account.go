// Package account is what matters about a Stellar account when a deployment is set up.
package account

// State is read from the account's ledger entry. All false when there is no such account.
type State struct {
	Exists bool
	// Revocable lets the issuer freeze a holder, and Clawback lets it take tokens back.
	Revocable, Clawback bool
	// Immutable means the account's flags can never be changed again.
	Immutable bool
}
