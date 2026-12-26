package chain

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"

	"github.com/casefreeze/kit/account"
	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/clients/rpcclient"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/network"
	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Deployer puts a new deployment on the chain. Everything it sends is signed by the token's issuer.
type Deployer struct {
	client *Client
	issuer *keypair.Full
}

// NewDeployer works through the given RPC server with the issuer's key.
func NewDeployer(rpcURL string, issuer *keypair.Full) *Deployer {
	return &Deployer{
		client: &Client{rpc: rpcclient.NewClient(rpcURL, &http.Client{Timeout: requestTimeout})},
		issuer: issuer,
	}
}

// Issuer is the account the key belongs to.
func (d *Deployer) Issuer() string { return d.issuer.Address() }

// Account reads an account's flags.
func (d *Deployer) Account(ctx context.Context, address string) (account.State, error) {
	var none account.State
	id, err := xdr.AddressToAccountId(address)
	if err != nil {
		return none, fmt.Errorf("%q is not an account: %w", address, err)
	}
	var key xdr.LedgerKey
	if err := key.SetAccount(id); err != nil {
		return none, err
	}
	entry, err := d.entry(ctx, key)
	if err != nil || entry == nil {
		return none, err
	}
	found, ok := entry.GetAccount()
	if !ok {
		return none, fmt.Errorf("reading the account %s: got %s", address, entry.Type)
	}
	flags := xdr.AccountFlags(found.Flags)
	return account.State{
		Exists:    true,
		Revocable: flags&xdr.AccountFlagsAuthRevocableFlag != 0,
		Clawback:  flags&xdr.AccountFlagsAuthClawbackEnabledFlag != 0,
		Immutable: flags&xdr.AccountFlagsAuthImmutableFlag != 0,
	}, nil
}

// EnableClawback lets the issuer freeze holders and take tokens back from trustlines made from now on.
func (d *Deployer) EnableClawback(ctx context.Context) error {
	_, sequence, err := d.client.account(ctx, d.Issuer())
	if err != nil {
		return err
	}
	_, err = d.client.send(ctx, sequence, d.issuer, &txnbuild.SetOptions{
		SetFlags: []txnbuild.AccountFlag{txnbuild.AuthRevocable, txnbuild.AuthClawbackEnabled},
	})
	return err
}

// TokenAddress is where the asset contract of one of the issuer's tokens is, deployed or not.
func (d *Deployer) TokenAddress(code string) (string, error) {
	asset, err := d.asset(code)
	if err != nil {
		return "", err
	}
	id, err := asset.ContractID(network.TestNetworkPassphrase)
	if err != nil {
		return "", err
	}
	return strkey.Encode(strkey.VersionByteContract, id[:])
}

// Exists says whether a contract is deployed at the address.
func (d *Deployer) Exists(ctx context.Context, address string) (bool, error) {
	v, err := addressVal(address)
	if err != nil {
		return false, err
	}
	entry, err := d.entry(ctx, xdr.LedgerKey{
		Type: xdr.LedgerEntryTypeContractData,
		ContractData: &xdr.LedgerKeyContractData{
			Contract:   *v.Address,
			Key:        xdr.ScVal{Type: xdr.ScValTypeScvLedgerKeyContractInstance},
			Durability: xdr.ContractDataDurabilityPersistent,
		},
	})
	return entry != nil, err
}

// DeployToken creates the asset contract of one of the issuer's tokens.
func (d *Deployer) DeployToken(ctx context.Context, code string) error {
	asset, err := d.asset(code)
	if err != nil {
		return err
	}
	return d.submit(ctx, "creating the asset contract", xdr.HostFunction{
		Type: xdr.HostFunctionTypeHostFunctionTypeCreateContract,
		CreateContract: &xdr.CreateContractArgs{
			ContractIdPreimage: xdr.ContractIdPreimage{Type: xdr.ContractIdPreimageTypeContractIdPreimageFromAsset, FromAsset: &asset},
			Executable:         xdr.ContractExecutable{Type: xdr.ContractExecutableTypeContractExecutableStellarAsset},
		},
	})
}

// TokenAdmin is who the asset contract takes its orders from.
func (d *Deployer) TokenAdmin(ctx context.Context, token string) (string, error) {
	v, err := d.client.call(ctx, token, "admin")
	if err != nil {
		return "", err
	}
	admin, err := addressString(v)
	if err != nil {
		return "", fmt.Errorf("admin: %w", err)
	}
	return admin, nil
}

// Uploaded says whether this code is already on the chain.
func (d *Deployer) Uploaded(ctx context.Context, hash [32]byte) (bool, error) {
	entry, err := d.entry(ctx, xdr.LedgerKey{
		Type:         xdr.LedgerEntryTypeContractCode,
		ContractCode: &xdr.LedgerKeyContractCode{Hash: hash},
	})
	return entry != nil, err
}

// Upload puts the contract's code on the chain.
func (d *Deployer) Upload(ctx context.Context, wasm []byte) error {
	return d.submit(ctx, "uploading the contract's code", xdr.HostFunction{
		Type: xdr.HostFunctionTypeHostFunctionTypeUploadContractWasm,
		Wasm: &wasm,
	})
}

// RulesAddress is where Deploy will put a rules contract with this code and setup. The same two
// always give the same address, so running a setup again finds what it made before.
func (d *Deployer) RulesAddress(hash [32]byte, config contract.Config) (string, error) {
	preimage, _, err := d.deployment(hash, config)
	if err != nil {
		return "", err
	}
	raw, err := xdr.HashIdPreimage{
		Type: xdr.EnvelopeTypeEnvelopeTypeContractId,
		ContractId: &xdr.HashIdPreimageContractId{
			NetworkId:          xdr.Hash(network.ID(network.TestNetworkPassphrase)),
			ContractIdPreimage: preimage,
		},
	}.MarshalBinary()
	if err != nil {
		return "", err
	}
	id := sha256.Sum256(raw)
	return strkey.Encode(strkey.VersionByteContract, id[:])
}

// Deploy creates the rules contract from code already on the chain.
func (d *Deployer) Deploy(ctx context.Context, hash [32]byte, config contract.Config) error {
	preimage, args, err := d.deployment(hash, config)
	if err != nil {
		return err
	}
	code := xdr.Hash(hash)
	return d.submit(ctx, "creating the rules contract", xdr.HostFunction{
		Type: xdr.HostFunctionTypeHostFunctionTypeCreateContractV2,
		CreateContractV2: &xdr.CreateContractArgsV2{
			ContractIdPreimage: preimage,
			Executable:         xdr.ContractExecutable{Type: xdr.ContractExecutableTypeContractExecutableWasm, WasmHash: &code},
			ConstructorArgs:    args,
		},
	})
}

// SetAdmin hands the token's admin role to another contract.
func (d *Deployer) SetAdmin(ctx context.Context, token, admin string) error {
	to, err := addressVal(token)
	if err != nil {
		return err
	}
	next, err := addressVal(admin)
	if err != nil {
		return err
	}
	return d.submit(ctx, "set_admin", xdr.HostFunction{
		Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
		InvokeContract: &xdr.InvokeContractArgs{
			ContractAddress: *to.Address, FunctionName: "set_admin", Args: []xdr.ScVal{next},
		},
	})
}

// Config reads the setup of a rules contract.
func (d *Deployer) Config(ctx context.Context, rules string) (contract.Config, error) {
	client := *d.client
	client.rules = rules
	return client.Config(ctx)
}

// deployment is what names a rules contract: the issuer, and a salt made from its code and setup.
func (d *Deployer) deployment(hash [32]byte, config contract.Config) (xdr.ContractIdPreimage, []xdr.ScVal, error) {
	var none xdr.ContractIdPreimage
	token, err := addressVal(config.Token)
	if err != nil {
		return none, nil, err
	}
	officers, err := addresses(config.Officers...)
	if err != nil {
		return none, nil, err
	}
	reviewer, err := addressVal(config.Reviewer)
	if err != nil {
		return none, nil, err
	}
	list := xdr.ScVec(officers)
	pointer := &list
	args := []xdr.ScVal{
		token, {Type: xdr.ScValTypeScvVec, Vec: &pointer}, reviewer,
		u64Val(config.EmergencyWindow), u64Val(config.Cooldown), u64Val(config.Notice),
	}

	seed := append([]byte{}, hash[:]...)
	for _, arg := range args {
		raw, err := arg.MarshalBinary()
		if err != nil {
			return none, nil, err
		}
		seed = append(seed, raw...)
	}
	issuer, err := addressVal(d.Issuer())
	if err != nil {
		return none, nil, err
	}
	return xdr.ContractIdPreimage{
		Type: xdr.ContractIdPreimageTypeContractIdPreimageFromAddress,
		FromAddress: &xdr.ContractIdPreimageFromAddress{
			Address: *issuer.Address, Salt: xdr.Uint256(sha256.Sum256(seed)),
		},
	}, args, nil
}

func (d *Deployer) submit(ctx context.Context, label string, function xdr.HostFunction) error {
	// The issuer signs the transaction, which covers every approval the server asks of the sender. So
	// each must be for exactly what we built.
	onlyThis := func(_ context.Context, approvals []xdr.SorobanAuthorizationEntry) error {
		return onlySender(approvals, function)
	}
	// No target: a refusal here is not the rules contract's, so its error numbers do not apply.
	_, err := d.client.submit(ctx, d.issuer, "", label, function, onlyThis)
	return err
}

func (d *Deployer) asset(code string) (xdr.Asset, error) {
	return txnbuild.CreditAsset{Code: code, Issuer: d.Issuer()}.ToXDR()
}

// entry is one ledger entry, or nil when there is none.
func (d *Deployer) entry(ctx context.Context, key xdr.LedgerKey) (*xdr.LedgerEntryData, error) {
	encoded, err := xdr.MarshalBase64(key)
	if err != nil {
		return nil, err
	}
	resp, err := d.client.rpc.GetLedgerEntries(ctx, protocol.GetLedgerEntriesRequest{Keys: []string{encoded}})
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
