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

// send signs one operation with the sender's key, sends it, and waits for the result.
func (c *Client) send(ctx context.Context, sequence int64, sender *keypair.Full, op txnbuild.Operation) (protocol.GetTransactionResponse, error) {
	var none protocol.GetTransactionResponse
	tx, err := txnbuild.NewTransaction(txnbuild.TransactionParams{
		SourceAccount:        &txnbuild.SimpleAccount{AccountID: sender.Address(), Sequence: sequence},
		IncrementSequenceNum: true,
		Operations:           []txnbuild.Operation{op},
		BaseFee:              baseFee,
		Preconditions:        txnbuild.Preconditions{TimeBounds: txnbuild.NewTimeout(int64(confirmTimeout.Seconds()))},
	})
	if err != nil {
		return none, err
	}
	if tx, err = tx.Sign(network.TestNetworkPassphrase, sender); err != nil {
		return none, err
	}
	hash, err := tx.HashHex(network.TestNetworkPassphrase)
	if err != nil {
		return none, err
	}
	envelope, err := tx.Base64()
	if err != nil {
		return none, err
	}

	sent, err := c.rpc.SendTransaction(ctx, protocol.SendTransactionRequest{Transaction: envelope})
	if err != nil {
		return none, fmt.Errorf("transaction %s: %w: %w", hash, ErrUnconfirmed, err)
	}
	if sent.Status != "PENDING" && sent.Status != "DUPLICATE" {
		return none, fmt.Errorf("the network did not take the transaction (%s); nothing was changed", sent.Status)
	}

	wait, cancel := context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	result, err := c.rpc.PollTransaction(wait, hash)
	if err != nil {
		return none, fmt.Errorf("transaction %s: %w: %w", hash, ErrUnconfirmed, err)
	}
	if result.Status != protocol.TransactionStatusSuccess {
		return none, fmt.Errorf("transaction %s failed on chain; nothing was changed", hash)
	}
	return result, nil
}
