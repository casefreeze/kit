package chain

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/casefreeze/kit/account"
	"github.com/stellar/go-stellar-sdk/keypair"
	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// signer is a key and the account it signs for. Usually that is the key's own account, but an
// account can list other keys, for example a spare kept in case the first is lost.
type signer struct {
	account string
	key     *keypair.Full
}

// own is a key signing for its own account.
func own(key *keypair.Full) signer { return signer{key.Address(), key} }

var errNotItsKey = errors.New("that key does not sign for")

// maySign says why the key cannot sign for the account by itself, or nil when it can. An officer's
// key never signs for another account: one person would then count twice, and the reviewer would
// not be independent.
func (c *Client) maySign(ctx context.Context, address string, key *keypair.Full, officers []string) error {
	state, err := c.Account(ctx, address)
	if err != nil {
		return err
	}
	if !state.Exists {
		return fmt.Errorf("there is no account %s on testnet", address)
	}
	weight := state.Keys[key.Address()]
	switch {
	case weight == 0:
		return fmt.Errorf("%w %s", errNotItsKey, address)
	case key.Address() != address && slices.Contains(officers, key.Address()):
		return fmt.Errorf("that is an officer's key, and an officer cannot sign for %s", address)
	case !state.ActsAlone(key.Address()):
		return fmt.Errorf("on its own that key has weight %d and %s asks for %d; the kit signs with one key",
			weight, address, state.Needs)
	}
	return nil
}

// Account reads an account: its flags and the keys that count for it. All empty when there is no
// such account.
func (c *Client) Account(ctx context.Context, address string) (account.State, error) {
	var none account.State
	id, err := xdr.AddressToAccountId(address)
	if err != nil {
		return none, fmt.Errorf("%q is not an account: %w", address, err)
	}
	var key xdr.LedgerKey
	if err := key.SetAccount(id); err != nil {
		return none, err
	}
	entry, err := c.entry(ctx, key)
	if err != nil || entry == nil {
		return none, err
	}
	found, ok := entry.GetAccount()
	if !ok {
		return none, fmt.Errorf("reading the account %s: got %s", address, entry.Type)
	}

	// The thresholds are, in order: the account's own key's weight, low, medium and high. A
	// signature inside a contract call has to reach medium, and the transaction itself low.
	keys := map[string]uint32{}
	if weight := found.Thresholds[0]; weight > 0 {
		keys[address] = uint32(weight)
	}
	for _, other := range found.Signers {
		if other.Key.Type == xdr.SignerKeyTypeSignerKeyTypeEd25519 && other.Weight > 0 {
			keys[other.Key.Address()] = uint32(other.Weight)
		}
	}
	flags := xdr.AccountFlags(found.Flags)
	return account.State{
		Exists:    true,
		Revocable: flags&xdr.AccountFlagsAuthRevocableFlag != 0,
		Clawback:  flags&xdr.AccountFlagsAuthClawbackEnabledFlag != 0,
		Immutable: flags&xdr.AccountFlagsAuthImmutableFlag != 0,
		Keys:      keys,
		Needs:     uint32(max(found.Thresholds[1], found.Thresholds[2], 1)),
	}, nil
}

// entry is one ledger entry, or nil when there is none.
func (c *Client) entry(ctx context.Context, key xdr.LedgerKey) (*xdr.LedgerEntryData, error) {
	encoded, err := xdr.MarshalBase64(key)
	if err != nil {
		return nil, err
	}
	resp, err := c.rpc.GetLedgerEntries(ctx, protocol.GetLedgerEntriesRequest{Keys: []string{encoded}})
	if err != nil {
		return nil, fmt.Errorf("reading the ledger: %w", err)
	}
	if len(resp.Entries) == 0 {
		return nil, nil
	}
	var entry xdr.LedgerEntryData
	if err := xdr.SafeUnmarshalBase64(resp.Entries[0].DataXDR, &entry); err != nil {
		return nil, fmt.Errorf("reading the ledger: %w", err)
	}
	return &entry, nil
}
