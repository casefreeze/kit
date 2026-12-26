package chain

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// ErrRefusedToSign means the RPC server asked for a signature this kit will not give.
var ErrRefusedToSign = errors.New("refused to sign")

// signApprovals signs the approvals that other people than the sender have to give. They come from
// the RPC server, so each must permit exactly the call we built, nothing under it, and only for a
// signer we were given.
func signApprovals(approvals []xdr.SorobanAuthorizationEntry, call xdr.InvokeContractArgs,
	signers map[string]*keypair.Full, expiration uint32) error {
	want, err := call.MarshalBinary()
	if err != nil {
		return err
	}
	signed := map[string]bool{}
	for i := range approvals {
		entry := &approvals[i]
		root := entry.RootInvocation
		if root.Function.ContractFn == nil || len(root.SubInvocations) != 0 {
			return fmt.Errorf("%w: the RPC server asked for permission for more than this call", ErrRefusedToSign)
		}
		got, err := root.Function.ContractFn.MarshalBinary()
		if err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("%w: the RPC server asked for permission to make a different call", ErrRefusedToSign)
		}

		if entry.Credentials.Type == xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
			continue // covered by the sender's signature on the transaction
		}
		credentials, err := addressCredentials(entry)
		if err != nil {
			return err
		}
		address, err := credentials.Address.String()
		if err != nil {
			return err
		}
		signer, ok := signers[address]
		if !ok || signed[address] {
			return fmt.Errorf("%w: the RPC server asked for an approval from %s", ErrRefusedToSign, address)
		}
		signed[address] = true
		if err := signEntry(entry, signer, expiration); err != nil {
			return err
		}
	}
	for address := range signers {
		if !signed[address] {
			return fmt.Errorf("%w: the contract did not ask %s to approve, so this is not the call you meant",
				ErrRefusedToSign, address)
		}
	}
	return nil
}

// onlySender allows approvals that the sender's signature on the transaction covers, for exactly
// this host function and nothing under it.
func onlySender(approvals []xdr.SorobanAuthorizationEntry, function xdr.HostFunction) error {
	for _, entry := range approvals {
		if entry.Credentials.Type != xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
			return fmt.Errorf("%w: the RPC server asked for an approval from someone else", ErrRefusedToSign)
		}
		root := entry.RootInvocation
		var got, want interface{ MarshalBinary() ([]byte, error) }
		switch {
		case function.InvokeContract != nil && root.Function.ContractFn != nil:
			got, want = root.Function.ContractFn, function.InvokeContract
		case function.CreateContract != nil && root.Function.CreateContractHostFn != nil:
			got, want = root.Function.CreateContractHostFn, function.CreateContract
		case function.CreateContractV2 != nil && root.Function.CreateContractV2HostFn != nil:
			got, want = root.Function.CreateContractV2HostFn, function.CreateContractV2
		default:
			return fmt.Errorf("%w: the RPC server asked for permission to do something else", ErrRefusedToSign)
		}
		a, err := got.MarshalBinary()
		if err != nil {
			return err
		}
		b, err := want.MarshalBinary()
		if err != nil {
			return err
		}
		if !bytes.Equal(a, b) || len(root.SubInvocations) != 0 {
			return fmt.Errorf("%w: the RPC server asked for permission for more than was built", ErrRefusedToSign)
		}
	}
	return nil
}

// addressCredentials is the part of an approval that someone other than the sender fills in.
func addressCredentials(entry *xdr.SorobanAuthorizationEntry) (*xdr.SorobanAddressCredentials, error) {
	switch {
	case entry.Credentials.Type == xdr.SorobanCredentialsTypeSorobanCredentialsAddress && entry.Credentials.Address != nil:
		return entry.Credentials.Address, nil
	case entry.Credentials.Type == xdr.SorobanCredentialsTypeSorobanCredentialsAddressV2 && entry.Credentials.AddressV2 != nil:
		return entry.Credentials.AddressV2, nil
	default:
		return nil, fmt.Errorf("%w: unknown kind of approval %s", ErrRefusedToSign, entry.Credentials.Type)
	}
}

// signEntry signs one approval, good until the given ledger.
func signEntry(entry *xdr.SorobanAuthorizationEntry, signer *keypair.Full, expiration uint32) error {
	credentials, err := addressCredentials(entry)
	if err != nil {
		return err
	}
	credentials.SignatureExpirationLedger = xdr.Uint32(expiration)
	payload, err := approvalHash(entry.Credentials.Type, *credentials, entry.RootInvocation)
	if err != nil {
		return err
	}
	signature, err := signer.Sign(payload[:])
	if err != nil {
		return err
	}
	credentials.Signature = accountSignature(signer, signature)
	return nil
}

// approvalHash is what an approver signs. It includes the network, so a testnet approval is worth
// nothing anywhere else.
func approvalHash(kind xdr.SorobanCredentialsType, credentials xdr.SorobanAddressCredentials,
	invocation xdr.SorobanAuthorizedInvocation) ([32]byte, error) {
	id := xdr.Hash(network.ID(network.TestNetworkPassphrase))
	preimage := xdr.HashIdPreimage{
		Type: xdr.EnvelopeTypeEnvelopeTypeSorobanAuthorization,
		SorobanAuthorization: &xdr.HashIdPreimageSorobanAuthorization{
			NetworkId:                 id,
			Nonce:                     credentials.Nonce,
			SignatureExpirationLedger: credentials.SignatureExpirationLedger,
			Invocation:                invocation,
		},
	}
	// The newer kind also binds the approval to the approver's address.
	if kind == xdr.SorobanCredentialsTypeSorobanCredentialsAddressV2 {
		preimage = xdr.HashIdPreimage{
			Type: xdr.EnvelopeTypeEnvelopeTypeSorobanAuthorizationWithAddress,
			SorobanAuthorizationWithAddress: &xdr.HashIdPreimageSorobanAuthorizationWithAddress{
				NetworkId:                 id,
				Nonce:                     credentials.Nonce,
				SignatureExpirationLedger: credentials.SignatureExpirationLedger,
				Address:                   credentials.Address,
				Invocation:                invocation,
			},
		}
	}
	raw, err := preimage.MarshalBinary()
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(raw), nil
}

// accountSignature is the shape a classic account's signature takes inside a contract call.
func accountSignature(signer *keypair.Full, signature []byte) xdr.ScVal {
	public := xdr.ScBytes(keyBytes(signer))
	sig := xdr.ScBytes(signature)
	publicName, signatureName := xdr.ScSymbol("public_key"), xdr.ScSymbol("signature")
	fields := &xdr.ScMap{
		{Key: xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &publicName}, Val: xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &public}},
		{Key: xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &signatureName}, Val: xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &sig}},
	}
	list := &xdr.ScVec{{Type: xdr.ScValTypeScvMap, Map: &fields}}
	return xdr.ScVal{Type: xdr.ScValTypeScvVec, Vec: &list}
}
