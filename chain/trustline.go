package chain

import (
	"context"
	"fmt"
	"strings"

	"github.com/casefreeze/kit/trustline"
	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Trustline is how far the holder can use the token right now.
func (c *Client) Trustline(ctx context.Context, holder string) (trustline.State, error) {
	// A contract has no trustline. The asset contract holds its flag, which is all or nothing.
	if strkey.IsValidContractAddress(holder) {
		return c.contractHolder(ctx, holder)
	}
	line, err := c.line(ctx, holder)
	if err != nil {
		return 0, err
	}
	if line == nil {
		return trustline.Missing, nil
	}
	return stateOf(xdr.TrustLineFlags(line.Flags)), nil
}

// Holding is what the holder has, and how much of it can be taken back.
func (c *Client) Holding(ctx context.Context, holder string) (trustline.Holding, error) {
	var none trustline.Holding
	if strkey.IsValidContractAddress(holder) {
		return c.contractHolding(ctx, holder)
	}
	line, err := c.line(ctx, holder)
	if err != nil || line == nil {
		return none, err
	}
	held := trustline.Holding{
		Balance:  int64(line.Balance),
		Clawback: xdr.TrustLineFlags(line.Flags)&xdr.TrustLineFlagsTrustlineClawbackEnabledFlag != 0,
	}
	if v1, ok := line.Ext.GetV1(); ok {
		held.Offered = int64(v1.Liabilities.Selling)
	}
	return held, nil
}

// TokenCode is the token's asset code.
func (c *Client) TokenCode(ctx context.Context) (string, error) {
	code, _, err := c.codeAndIssuer(ctx)
	return code, err
}

// line is the holder's trustline, or nil when they have none.
func (c *Client) line(ctx context.Context, holder string) (*xdr.TrustLineEntry, error) {
	account, err := xdr.AddressToAccountId(holder)
	if err != nil {
		return nil, fmt.Errorf("holder %q: %w", holder, err)
	}
	asset, err := c.tokenAsset(ctx)
	if err != nil {
		return nil, err
	}
	var key xdr.LedgerKey
	if err := key.SetTrustline(account, asset.ToTrustLineAsset()); err != nil {
		return nil, err
	}
	encoded, err := xdr.MarshalBase64(key)
	if err != nil {
		return nil, err
	}
	resp, err := c.rpc.GetLedgerEntries(ctx, protocol.GetLedgerEntriesRequest{Keys: []string{encoded}})
	if err != nil {
		return nil, fmt.Errorf("reading the trustline of %s: %w", holder, err)
	}
	if len(resp.Entries) == 0 {
		return nil, nil
	}
	var entry xdr.LedgerEntryData
	if err := xdr.SafeUnmarshalBase64(resp.Entries[0].DataXDR, &entry); err != nil {
		return nil, fmt.Errorf("reading the trustline of %s: %w", holder, err)
	}
	line, ok := entry.GetTrustLine()
	if !ok {
		return nil, fmt.Errorf("reading the trustline of %s: got %s", holder, entry.Type)
	}
	return &line, nil
}

func stateOf(flags xdr.TrustLineFlags) trustline.State {
	switch {
	case flags&xdr.TrustLineFlagsAuthorizedFlag != 0:
		return trustline.Authorized
	case flags&xdr.TrustLineFlagsAuthorizedToMaintainLiabilitiesFlag != 0:
		return trustline.Limited
	default:
		return trustline.Revoked
	}
}

func (c *Client) contractHolder(ctx context.Context, holder string) (trustline.State, error) {
	config, err := c.Config(ctx)
	if err != nil {
		return 0, err
	}
	arg, err := addressVal(holder)
	if err != nil {
		return 0, err
	}
	authorized, err := c.callBool(ctx, config.Token, "authorized", arg)
	if err != nil {
		return 0, err
	}
	if authorized {
		return trustline.Authorized, nil
	}
	return trustline.Revoked, nil
}

// contractHolding reads a contract's balance from the asset contract. Whether tokens can be taken
// from it is left to the contract's own answer.
func (c *Client) contractHolding(ctx context.Context, holder string) (trustline.Holding, error) {
	var none trustline.Holding
	config, err := c.Config(ctx)
	if err != nil {
		return none, err
	}
	arg, err := addressVal(holder)
	if err != nil {
		return none, err
	}
	v, err := c.call(ctx, config.Token, "balance", arg)
	if err != nil {
		return none, err
	}
	balance, ok := amountOf(v)
	if !ok {
		return none, fmt.Errorf("balance: got %s, want an amount", v.Type)
	}
	return trustline.Holding{Balance: balance, Clawback: true}, nil
}

// tokenAsset is the classic asset behind the token. The asset contract names itself CODE:ISSUER.
func (c *Client) tokenAsset(ctx context.Context) (xdr.Asset, error) {
	if c.asset != nil {
		return *c.asset, nil
	}
	var none xdr.Asset
	config, err := c.Config(ctx)
	if err != nil {
		return none, err
	}
	v, err := c.call(ctx, config.Token, "name")
	if err != nil {
		return none, err
	}
	name, ok := v.GetStr()
	if !ok {
		return none, fmt.Errorf("name: got %s, want text", v.Type)
	}
	code, issuer, found := strings.Cut(string(name), ":")
	if !found {
		return none, fmt.Errorf("token %s is named %q, not CODE:ISSUER", config.Token, name)
	}
	asset, err := xdr.NewCreditAsset(code, issuer)
	if err != nil {
		return none, fmt.Errorf("token %s is named %q: %w", config.Token, name, err)
	}
	c.asset = &asset
	return asset, nil
}
