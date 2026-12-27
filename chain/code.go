package chain

import (
	"context"
	"errors"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// Code is the built contract that the rules contract runs, read from the chain. Another deployment
// made with it follows the same rules.
func (c *Client) Code(ctx context.Context) ([]byte, error) {
	rules, err := addressVal(c.rules)
	if err != nil {
		return nil, err
	}
	instance, err := c.entry(ctx, xdr.LedgerKey{
		Type: xdr.LedgerEntryTypeContractData,
		ContractData: &xdr.LedgerKeyContractData{
			Contract:   *rules.Address,
			Key:        xdr.ScVal{Type: xdr.ScValTypeScvLedgerKeyContractInstance},
			Durability: xdr.ContractDataDurabilityPersistent,
		},
	})
	if err != nil {
		return nil, err
	}
	if instance == nil || instance.ContractData == nil || instance.ContractData.Val.Instance == nil ||
		instance.ContractData.Val.Instance.Executable.WasmHash == nil {
		return nil, errors.New("there is no contract with code of its own at that address")
	}
	code, err := c.entry(ctx, xdr.LedgerKey{
		Type:         xdr.LedgerEntryTypeContractCode,
		ContractCode: &xdr.LedgerKeyContractCode{Hash: *instance.ContractData.Val.Instance.Executable.WasmHash},
	})
	if err != nil {
		return nil, err
	}
	if code == nil || code.ContractCode == nil {
		return nil, errors.New("the contract's code is no longer on the chain")
	}
	return code.ContractCode.Code, nil
}
