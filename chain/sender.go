package chain

import (
	"context"
	"net/http"

	"github.com/stellar/go-stellar-sdk/clients/rpcclient"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/txnbuild"
)

// Sender sends ordinary Stellar operations, such as new accounts, trustlines and payments. Cases are
// changed with a Writer, not with this.
type Sender struct{ client *Client }

// NewSender works through the given RPC server.
func NewSender(rpcURL string) *Sender {
	return &Sender{client: &Client{rpc: rpcclient.NewClient(rpcURL, &http.Client{Timeout: requestTimeout})}}
}

// Send puts the operations in one transaction, paid for by payer and signed by payer and the
// cosigners, and waits for the result. It returns the transaction's hash, which is empty when nothing
// was sent. A transaction that did not work is a *FailedError.
func (s *Sender) Send(ctx context.Context, payer *keypair.Full, ops []txnbuild.Operation,
	cosigners ...*keypair.Full) (string, error) {
	_, sequence, err := s.client.account(ctx, payer.Address())
	if err != nil {
		return "", err
	}
	_, hash, err := s.client.sendAll(ctx, sequence, own(payer), ops, cosigners...)
	return hash, err
}
