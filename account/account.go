// Package account is what matters about a Stellar account when a deployment is set up.
package account

// State is read from the account's ledger entry. All false when there is no such account.
type State struct {
	Exists bool
	// Revocable lets the issuer freeze a holder.
	Revocable bool
	// Immutable means the account's flags can never be changed again.
	Immutable bool
	// Keys holds the weight of every key that counts for the account, its own included. A key
	// with no weight is not in it.
	Keys map[string]uint32
	// Needs is the weight a signature has to reach.
	Needs uint32
}

// ActsAlone says whether this key's signature is enough by itself.
func (s State) ActsAlone(key string) bool { return s.Keys[key] > 0 && s.Keys[key] >= s.Needs }

// Locked says whether nobody can act for the account, even with all of its keys together.
func (s State) Locked() bool {
	var all uint32
	for _, weight := range s.Keys {
		all += weight
	}
	return all == 0 || all < s.Needs
}

// AloneKeys is how many keys can each act by themselves. With only one, losing it locks the account.
func (s State) AloneKeys() int {
	n := 0
	for key := range s.Keys {
		if s.ActsAlone(key) {
			n++
		}
	}
	return n
}
