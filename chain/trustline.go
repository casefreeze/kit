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
	account, err := xdr.AddressToAccountId(holder)
	if err != nil {
		return 0, fmt.Errorf("holder %q: %w", holder, err)
	}
	asset, err := c.tokenAsset(ctx)
	if err != nil {
		return 0, err
	}
	var key xdr.LedgerKey
	if err := key.SetTrustline(account, asset.ToTrustLineAsset()); err != nil {
		return 0, err
	}
	encoded, err := xdr.MarshalBase64(key)
	if err != nil {
		return 0, err
	}
	resp, err := c.rpc.GetLedgerEntries(ctx, protocol.GetLedgerEntriesRequest{Keys: []string{encoded}})
	if err != nil {
		return 0, fmt.Errorf("reading the trustline of %s: %w", holder, err)
	}
	if len(resp.Entries) == 0 {
		return trustline.Missing, nil
	}
	var entry xdr.LedgerEntryData
	if err := xdr.SafeUnmarshalBase64(resp.Entries[0].DataXDR, &entry); err != nil {
		return 0, fmt.Errorf("reading the trustline of %s: %w", holder, err)
	}
	line, ok := entry.GetTrustLine()
	if !ok {
		return 0, fmt.Errorf("reading the trustline of %s: got %s", holder, entry.Type)
	}
	return stateOf(xdr.TrustLineFlags(line.Flags)), nil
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
