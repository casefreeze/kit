// Package history is what was done to a token, as the network recorded it. The network keeps a record
// of every time an account is stopped or allowed, and of every token taken back, whoever did it.
package history

// Kind is what was done to an account.
type Kind string

const (
	// Stopped: the account can no longer send the token.
	Stopped Kind = "stopped"
	// Allowed: the account can send the token.
	Allowed Kind = "allowed"
	// Taken: tokens were taken back from the account.
	Taken Kind = "taken"
)

// Change is one thing done to one account.
type Change struct {
	Kind    Kind
	Account string
	// Amount is what was taken, in the token's smallest unit. Zero for the other kinds.
	Amount int64
	// At is the ledger time, in seconds.
	At uint64
	Tx string
	// ByRules means the rules contract took part in the same transaction.
	ByRules bool
}

// Log is every change the server still had. Public servers keep about a week.
type Log struct {
	Changes []Change
	// Since and Until are the times the log covers.
	Since, Until uint64
}
