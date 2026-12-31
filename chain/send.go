package chain

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/network"
	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/txnbuild"
)

const (
	// A transaction not included within this time can no longer be included.
	confirmTimeout = 90 * time.Second
	baseFee        = txnbuild.MinBaseFee * 100
)

// ErrUnconfirmed means a transaction was sent and may or may not have gone through.
var ErrUnconfirmed = errors.New("sent, but not confirmed; check with watch before trying again")

// FailedError is a transaction that was put in a ledger and did not work, so nothing was changed.
type FailedError struct {
	Hash string
	// ResultXDR is the network's own account of why, as it gave it.
	ResultXDR string
}

func (e *FailedError) Error() string {
	return fmt.Sprintf("transaction %s failed on chain; nothing was changed", e.Hash)
}

// account loads the sender, which must exist and hold enough for the fee.
func (c *Client) account(ctx context.Context, address string) (txnbuild.Account, int64, error) {
	if !strkey.IsValidEd25519PublicKey(address) {
		return nil, 0, fmt.Errorf("%q is not an account", address)
	}
	account, err := c.rpc.LoadAccount(ctx, address)
	if err != nil {
		return nil, 0, fmt.Errorf("loading the account %s (is it funded?): %w", address, err)
	}
	sequence, err := account.GetSequenceNumber()
	if err != nil {
		return nil, 0, err
	}
	return account, sequence, nil
}

// send signs one operation for the sender's account, sends it, and waits for the result.
func (c *Client) send(ctx context.Context, sequence int64, sender signer, op txnbuild.Operation) (protocol.GetTransactionResponse, error) {
	result, _, err := c.sendAll(ctx, sequence, sender, []txnbuild.Operation{op})
	return result, err
}

// sendAll is send for several operations, some of which other accounts have to sign as well. It also
// returns the transaction's hash, which is empty when nothing was sent.
func (c *Client) sendAll(ctx context.Context, sequence int64, sender signer, ops []txnbuild.Operation,
	cosigners ...*keypair.Full) (protocol.GetTransactionResponse, string, error) {
	var none protocol.GetTransactionResponse
	tx, err := build(sequence, sender.account, ops, confirmTimeout)
	if err != nil {
		return none, "", err
	}
	keys := append([]*keypair.Full{sender.key}, cosigners...)
	if tx, err = tx.Sign(network.TestNetworkPassphrase, keys...); err != nil {
		return none, "", err
	}
	hash, err := tx.HashHex(network.TestNetworkPassphrase)
	if err != nil {
		return none, "", err
	}
	envelope, err := tx.Base64()
	if err != nil {
		return none, "", err
	}
	return c.deliver(ctx, envelope, hash)
}

// build is an unsigned transaction from the account, which can be included for this long.
func build(sequence int64, account string, ops []txnbuild.Operation, within time.Duration) (*txnbuild.Transaction, error) {
	return txnbuild.NewTransaction(txnbuild.TransactionParams{
		SourceAccount:        &txnbuild.SimpleAccount{AccountID: account, Sequence: sequence},
		IncrementSequenceNum: true,
		Operations:           ops,
		BaseFee:              baseFee,
		Preconditions:        txnbuild.Preconditions{TimeBounds: txnbuild.NewTimeout(int64(within.Seconds()))},
	})
}

// deliver sends a signed transaction and waits for the result. It returns the hash too, which is empty when the
// network would not take it.
func (c *Client) deliver(ctx context.Context, envelope, hash string) (protocol.GetTransactionResponse, string, error) {
	var none protocol.GetTransactionResponse
	sent, err := c.rpc.SendTransaction(ctx, protocol.SendTransactionRequest{Transaction: envelope})
	if err != nil {
		return none, hash, fmt.Errorf("transaction %s: %w: %w", hash, ErrUnconfirmed, err)
	}
	if sent.Status != "PENDING" && sent.Status != "DUPLICATE" {
		return none, "", fmt.Errorf("the network did not take the transaction (%s); nothing was changed", sent.Status)
	}

	wait, cancel := context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	result, err := c.rpc.PollTransaction(wait, hash)
	if err != nil {
		return none, hash, fmt.Errorf("transaction %s: %w: %w", hash, ErrUnconfirmed, err)
	}
	if result.Status != protocol.TransactionStatusSuccess {
		return none, hash, &FailedError{Hash: hash, ResultXDR: result.ResultXDR}
	}
	return result, hash, nil
}
