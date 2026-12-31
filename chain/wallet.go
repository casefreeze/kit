package chain

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// walletTime is how long a person has to read a transaction in their wallet and approve it.
const walletTime = 5 * time.Minute

// ErrNotAsAsked means a wallet handed back something else than it was given, or did not sign it.
var ErrNotAsAsked = errors.New("the wallet did not return the signed transaction it was given; nothing was sent")

// SignElsewhere has a transaction signed by someone who keeps their own key, such as a browser wallet. It is given
// the unsigned envelope and returns it signed, both in base64.
type SignElsewhere func(ctx context.Context, unsigned string) (string, error)

// Wallet makes a holder's calls for a holder whose key stays in their wallet: the appeal, and the release of a case
// whose time has run out.
type Wallet struct {
	client  *Client
	address string
	sign    SignElsewhere
}

var (
	_ contract.Appealer     = (*Wallet)(nil)
	_ contract.LateReleaser = (*Wallet)(nil)
)

// Wallet returns the holder at address, who signs elsewhere. A holder that is a contract has no wallet to sign with.
func (c *Client) Wallet(address string, sign SignElsewhere) *Wallet {
	return &Wallet{client: c, address: address, sign: sign}
}

// Appeal asks the reviewer to look at a case. The wallet is opened only for the holder of that case.
func (w *Wallet) Appeal(ctx context.Context, id uint64, appeal contract.Fingerprint) error {
	opened, err := w.client.Case(ctx, id)
	if err != nil {
		return err
	}
	if opened.Holder != w.address {
		return fmt.Errorf("only the holder can appeal: case %d is about %s", id, opened.Holder)
	}
	return w.invoke(ctx, "appeal", u64Val(id), bytesVal(appeal[:]))
}

// ReleaseExpired lifts a freeze that got no order in time. Anyone may; here the wallet's own account sends it and
// pays the fee, so payer has to be that account.
func (w *Wallet) ReleaseExpired(ctx context.Context, payer string, id uint64) error {
	return w.release(ctx, payer, "release_expired", id)
}

// ReleaseUnanswered lifts a freeze whose appeal got no answer in time. payer is as for ReleaseExpired.
func (w *Wallet) ReleaseUnanswered(ctx context.Context, payer string, id uint64) error {
	return w.release(ctx, payer, "release_unanswered", id)
}

func (w *Wallet) release(ctx context.Context, payer, function string, id uint64) error {
	if payer != w.address {
		return fmt.Errorf("a wallet can only pay from its own account, %s", w.address)
	}
	return w.invoke(ctx, function, u64Val(id))
}

// Accept lets the holder be given a token, by opening their trustline for it.
func (w *Wallet) Accept(ctx context.Context, code, issuer string) error {
	line, err := txnbuild.CreditAsset{Code: code, Issuer: issuer}.ToChangeTrustAsset()
	if err != nil {
		return fmt.Errorf("%s:%s is not a token: %w", code, issuer, err)
	}
	accept := &txnbuild.ChangeTrust{Line: line}
	if err := accept.Validate(); err != nil {
		return fmt.Errorf("%s:%s is not a token: %w", code, issuer, err)
	}
	_, sequence, err := w.client.account(ctx, w.address)
	if err != nil {
		return err
	}
	return w.send(ctx, sequence, accept)
}

// invoke calls the rules contract. The wallet is asked for that call with nothing under it, and only the transaction
// it was asked to sign is sent.
func (w *Wallet) invoke(ctx context.Context, function string, args ...xdr.ScVal) error {
	call, err := w.client.rulesCall(function, args...)
	if err != nil {
		return err
	}
	host := xdr.HostFunction{Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract, InvokeContract: &call}
	sequence, op, err := w.client.assemble(ctx, w.address, w.client.rules, function, host,
		func(_ context.Context, approvals []xdr.SorobanAuthorizationEntry) error {
			return onlySender(approvals, host)
		})
	if err != nil {
		return err
	}
	return w.send(ctx, sequence, op)
}

// send opens the wallet on one operation, and sends it only if what comes back is that transaction, signed.
func (w *Wallet) send(ctx context.Context, sequence int64, op txnbuild.Operation) error {
	tx, err := build(sequence, w.address, []txnbuild.Operation{op}, walletTime)
	if err != nil {
		return err
	}
	hash, err := tx.HashHex(network.TestNetworkPassphrase)
	if err != nil {
		return err
	}
	unsigned, err := tx.Base64()
	if err != nil {
		return err
	}
	signed, err := w.sign(ctx, unsigned)
	if err != nil {
		return fmt.Errorf("not signed, so nothing was sent: %w", err)
	}
	if !signedAsAsked(signed, hash) {
		return ErrNotAsAsked
	}
	_, _, err = w.client.deliver(ctx, signed, hash)
	return err
}

// signedAsAsked says whether the envelope is the transaction with this hash, with a signature on it. The hash covers
// everything but the signatures, so nothing in it can have been changed.
func signedAsAsked(envelope, hash string) bool {
	parsed, err := txnbuild.TransactionFromXDR(envelope)
	if err != nil {
		return false
	}
	tx, ok := parsed.Transaction()
	if !ok || len(tx.Signatures()) == 0 {
		return false
	}
	got, err := tx.HashHex(network.TestNetworkPassphrase)
	return err == nil && got == hash
}
