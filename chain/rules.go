package chain

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/stellar/go-stellar-sdk/clients/rpcclient"
	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// ErrNoRules means a token is not run by a contract like CaseFreeze.
var ErrNoRules = errors.New("no rules contract runs this token")

// FindRules is the address of the rules contract that runs a token written as CODE:ISSUER. A holder
// knows their token, not the contract behind it.
func FindRules(ctx context.Context, rpcURL, token string) (string, error) {
	code, issuer, _ := strings.Cut(token, ":")
	asset, err := xdr.NewCreditAsset(code, issuer)
	if err != nil {
		return "", fmt.Errorf("%q is not a token written as CODE:ISSUER: %w", token, err)
	}
	address, err := tokenAddress(asset)
	if err != nil {
		return "", err
	}
	client := &Client{rpc: rpcclient.NewClient(rpcURL, &http.Client{Timeout: requestTimeout})}
	exists, err := client.exists(ctx, address)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", fmt.Errorf("%w: it has no asset contract", ErrNoRules)
	}
	admin, err := client.tokenAdmin(ctx, address)
	if err != nil {
		return "", err
	}
	if !strkey.IsValidContractAddress(admin) {
		return "", fmt.Errorf("%w: it takes orders from the account %s", ErrNoRules, admin)
	}
	client.rules = admin
	config, err := client.Config(ctx)
	if errors.Is(err, errNoAnswer) {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("%s runs this token and may not be a CaseFreeze contract: %w", admin, err)
	}
	if config.Token != address {
		return "", fmt.Errorf("%w: %s runs it, but was set up for another token", ErrNoRules, admin)
	}
	return admin, nil
}

// tokenAddress is where a token's asset contract is, deployed or not.
func tokenAddress(asset xdr.Asset) (string, error) {
	id, err := asset.ContractID(network.TestNetworkPassphrase)
	if err != nil {
		return "", err
	}
	return strkey.Encode(strkey.VersionByteContract, id[:])
}

// TokenAdmin is who the token takes its orders from: this rules contract, unless it was handed back.
func (c *Client) TokenAdmin(ctx context.Context) (string, error) {
	config, err := c.Config(ctx)
	if err != nil {
		return "", err
	}
	return c.tokenAdmin(ctx, config.Token)
}

// tokenAdmin is who an asset contract takes its orders from.
func (c *Client) tokenAdmin(ctx context.Context, token string) (string, error) {
	v, err := c.call(ctx, token, "admin")
	if err != nil {
		return "", err
	}
	admin, err := addressString(v)
	if err != nil {
		return "", fmt.Errorf("admin: %w", err)
	}
	return admin, nil
}

// exists says whether a contract is deployed at the address.
func (c *Client) exists(ctx context.Context, address string) (bool, error) {
	v, err := addressVal(address)
	if err != nil {
		return false, err
	}
	entry, err := c.entry(ctx, xdr.LedgerKey{
		Type: xdr.LedgerEntryTypeContractData,
		ContractData: &xdr.LedgerKeyContractData{
			Contract:   *v.Address,
			Key:        xdr.ScVal{Type: xdr.ScValTypeScvLedgerKeyContractInstance},
			Durability: xdr.ContractDataDurabilityPersistent,
		},
	})
	return entry != nil, err
}
