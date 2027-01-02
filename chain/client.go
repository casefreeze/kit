// Package chain reads and changes one CaseFreeze deployment through Stellar RPC. Reads are
// simulated and never sent, so they need no key.
package chain

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/clients/rpcclient"
	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// TestnetRPC is the public testnet server.
const TestnetRPC = "https://soroban-testnet.stellar.org"

const (
	requestTimeout = 30 * time.Second
	// A simulated read is never submitted, so its source account does not have to exist.
	readSource = "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF"
)

// errNoAnswer means the RPC server did not run a call, which says nothing about the contract.
var errNoAnswer = errors.New("asking the RPC server")

// Client reads one rules contract. It is not safe for use by several goroutines.
type Client struct {
	rpc   *rpcclient.Client
	rules string
	// asset is the token's classic asset, read once.
	asset *xdr.Asset
}

var _ contract.Reader = (*Client)(nil)

// New reads the rules contract at the given address through the given RPC server.
func New(rpcURL, rules string) (*Client, error) {
	if !strkey.IsValidContractAddress(rules) {
		return nil, fmt.Errorf("%q is not a contract address", rules)
	}
	return &Client{
		rpc:   rpcclient.NewClient(rpcURL, &http.Client{Timeout: requestTimeout}),
		rules: rules,
	}, nil
}

// Config is how the contract was set up.
func (c *Client) Config(ctx context.Context) (contract.Config, error) {
	v, err := c.call(ctx, c.rules, "config")
	if err != nil {
		return contract.Config{}, err
	}
	return decodeConfig(v)
}

// Case reads one case.
func (c *Client) Case(ctx context.Context, id uint64) (contract.Case, error) {
	v, err := c.call(ctx, c.rules, "case", u64Val(id))
	if err != nil {
		return contract.Case{}, err
	}
	return decodeCase(v)
}

// CaseCount is how many cases were ever opened.
func (c *Client) CaseCount(ctx context.Context) (uint64, error) {
	v, err := c.call(ctx, c.rules, "case_count")
	if err != nil {
		return 0, err
	}
	n, ok := v.GetU64()
	if !ok {
		return 0, fmt.Errorf("case_count: got %s, want a u64", v.Type)
	}
	return uint64(n), nil
}

// OpenCases is how many open cases a holder has.
func (c *Client) OpenCases(ctx context.Context, holder string) (uint32, error) {
	arg, err := addressVal(holder)
	if err != nil {
		return 0, err
	}
	v, err := c.call(ctx, c.rules, "open_cases", arg)
	if err != nil {
		return 0, err
	}
	n, ok := v.GetU32()
	if !ok {
		return 0, fmt.Errorf("open_cases: got %s, want a u32", v.Type)
	}
	return uint32(n), nil
}

// Bypassed asks the contract whether someone went around it for this holder.
func (c *Client) Bypassed(ctx context.Context, holder string) (bool, error) {
	arg, err := addressVal(holder)
	if err != nil {
		return false, err
	}
	return c.callBool(ctx, c.rules, "bypassed", arg)
}

// Held is the issuer's hold on a holder, and nil when there is none. A contract from before holds
// has none.
func (c *Client) Held(ctx context.Context, holder string) (*contract.Hold, error) {
	arg, err := addressVal(holder)
	if err != nil {
		return nil, err
	}
	v, err := c.call(ctx, c.rules, "held", arg)
	if errors.Is(err, errNoSuchCall) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeHold(v)
}

// LedgerTime is the close time of the latest ledger, which is the clock the contract uses.
func (c *Client) LedgerTime(ctx context.Context) (uint64, error) {
	latest, err := c.rpc.GetLatestLedger(ctx)
	if err != nil {
		return 0, fmt.Errorf("asking the RPC server for the latest ledger: %w", err)
	}
	if latest.LedgerCloseTime <= 0 {
		return 0, errors.New("the RPC server gave no ledger time")
	}
	return uint64(latest.LedgerCloseTime), nil
}

func (c *Client) callBool(ctx context.Context, target, function string, args ...xdr.ScVal) (bool, error) {
	v, err := c.call(ctx, target, function, args...)
	if err != nil {
		return false, err
	}
	b, ok := v.GetB()
	if !ok {
		return false, fmt.Errorf("%s: got %s, want a bool", function, v.Type)
	}
	return b, nil
}

// call simulates a read-only contract call and returns what it returned. A read that fails is an
// error, never an empty answer: a watcher must not report "all fine" because it could not look.
func (c *Client) call(ctx context.Context, target, function string, args ...xdr.ScVal) (xdr.ScVal, error) {
	var none xdr.ScVal
	to, err := addressVal(target)
	if err != nil {
		return none, err
	}
	tx, err := txnbuild.NewTransaction(txnbuild.TransactionParams{
		SourceAccount:        &txnbuild.SimpleAccount{AccountID: readSource},
		IncrementSequenceNum: true,
		Operations: []txnbuild.Operation{&txnbuild.InvokeHostFunction{HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: *to.Address,
				FunctionName:    xdr.ScSymbol(function),
				Args:            args,
			},
		}}},
		BaseFee:       txnbuild.MinBaseFee,
		Preconditions: txnbuild.Preconditions{TimeBounds: txnbuild.NewInfiniteTimeout()},
	})
	if err != nil {
		return none, err
	}
	envelope, err := tx.Base64()
	if err != nil {
		return none, err
	}
	resp, err := c.rpc.SimulateTransaction(ctx, protocol.SimulateTransactionRequest{Transaction: envelope})
	if err != nil {
		return none, fmt.Errorf("%s: %w: %w", function, errNoAnswer, err)
	}
	if resp.Error != "" {
		return none, c.refusal(ctx, target, function, resp.Error)
	}
	if len(resp.Results) != 1 || resp.Results[0].ReturnValueXDR == nil {
		return none, fmt.Errorf("%s: the RPC server returned no result", function)
	}
	var v xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(*resp.Results[0].ReturnValueXDR, &v); err != nil {
		return none, fmt.Errorf("%s: reading the result: %w", function, err)
	}
	return v, nil
}
