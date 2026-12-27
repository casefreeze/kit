package fakerpc

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"

	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// BySender is an approval covered by the transaction's own signature.
func BySender(call xdr.InvokeContractArgs) xdr.SorobanAuthorizationEntry {
	return xdr.SorobanAuthorizationEntry{
		Credentials:    xdr.SorobanCredentials{Type: xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount},
		RootInvocation: invocation(call),
	}
}

// ByAddress is an approval someone other than the sender has to sign.
func ByAddress(call xdr.InvokeContractArgs, address xdr.ScAddress) xdr.SorobanAuthorizationEntry {
	return xdr.SorobanAuthorizationEntry{
		Credentials: xdr.SorobanCredentials{
			Type:    xdr.SorobanCredentialsTypeSorobanCredentialsAddress,
			Address: &xdr.SorobanAddressCredentials{Address: address, Nonce: 7, Signature: Void()},
		},
		RootInvocation: invocation(call),
	}
}

// ForRotation asks for approval of a change of officers as the contract does: from the second
// officer, the reviewer and everyone who is not yet an officer.
func ForRotation(reviewer string, now ...string) func(xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
	return func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
		if call.FunctionName != "rotate_officers" {
			return []xdr.SorobanAuthorizationEntry{BySender(call)}
		}
		approvals := []xdr.SorobanAuthorizationEntry{
			BySender(call),
			ByAddress(call, *call.Args[1].Address),
			ByAddress(call, *Address(reviewer).Address),
		}
		officers, _ := call.Args[2].GetVec()
		for _, officer := range *officers {
			address, err := officer.Address.String()
			if err == nil && !slices.Contains(now, address) {
				approvals = append(approvals, ByAddress(call, *officer.Address))
			}
		}
		return approvals
	}
}

func invocation(call xdr.InvokeContractArgs) xdr.SorobanAuthorizedInvocation {
	return xdr.SorobanAuthorizedInvocation{Function: xdr.SorobanAuthorizedFunction{
		Type:       xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeContractFn,
		ContractFn: &call,
	}}
}

// send checks a transaction's signatures and applies it.
func (s *Server) send(envelope string) (any, error) {
	var tx xdr.TransactionEnvelope
	if err := xdr.SafeUnmarshalBase64(envelope, &tx); err != nil {
		return nil, err
	}
	hash, err := network.HashTransactionInEnvelope(tx, network.TestNetworkPassphrase)
	if err != nil {
		return nil, err
	}
	// One signature for every account that pays or acts, and no more.
	accounts := []string{tx.SourceAccount().ToAccountId().Address()}
	for _, op := range tx.Operations() {
		if op.SourceAccount == nil {
			continue
		}
		if source := op.SourceAccount.ToAccountId().Address(); !slices.Contains(accounts, source) {
			accounts = append(accounts, source)
		}
	}
	if len(tx.Signatures()) != len(accounts) {
		return nil, fmt.Errorf("want %d signatures", len(accounts))
	}
	for i, account := range accounts {
		if !s.signedBySender(account, hash[:], tx.Signatures()[i].Signature) {
			return nil, errors.New("the sender's signature is wrong")
		}
	}
	op := tx.Operations()[0]
	if invoke, ok := op.Body.GetInvokeHostFunctionOp(); ok {
		for _, entry := range invoke.Auth {
			if err := s.verifyApproval(entry); err != nil {
				return nil, err
			}
		}
	}
	s.Sent = append(s.Sent, tx)
	if s.SendStatus == "PENDING" && s.FinalStatus == "SUCCESS" && s.OnSend != nil {
		s.OnSend(op)
	}
	return map[string]any{"status": s.SendStatus, "hash": "00"}, nil
}

// signedBySender says whether the signature is by a key that counts for the sender's account.
func (s *Server) signedBySender(sender string, hash, signature []byte) bool {
	keys := []string{sender}
	for other := range s.keys(sender).Others {
		keys = append(keys, other)
	}
	for _, key := range keys {
		if s.counts(sender, key) && keypair.MustParseAddress(key).Verify(hash, signature) == nil {
			return true
		}
	}
	return false
}

// verifyApproval checks a signed approval the way the network does.
func (s *Server) verifyApproval(entry xdr.SorobanAuthorizationEntry) error {
	var credentials *xdr.SorobanAddressCredentials
	id := xdr.Hash(network.ID(network.TestNetworkPassphrase))
	var preimage xdr.HashIdPreimage
	switch entry.Credentials.Type {
	case xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount:
		return nil
	case xdr.SorobanCredentialsTypeSorobanCredentialsAddress:
		credentials = entry.Credentials.Address
		preimage = xdr.HashIdPreimage{
			Type: xdr.EnvelopeTypeEnvelopeTypeSorobanAuthorization,
			SorobanAuthorization: &xdr.HashIdPreimageSorobanAuthorization{
				NetworkId: id, Nonce: credentials.Nonce,
				SignatureExpirationLedger: credentials.SignatureExpirationLedger,
				Invocation:                entry.RootInvocation,
			},
		}
	case xdr.SorobanCredentialsTypeSorobanCredentialsAddressV2:
		credentials = entry.Credentials.AddressV2
		preimage = xdr.HashIdPreimage{
			Type: xdr.EnvelopeTypeEnvelopeTypeSorobanAuthorizationWithAddress,
			SorobanAuthorizationWithAddress: &xdr.HashIdPreimageSorobanAuthorizationWithAddress{
				NetworkId: id, Nonce: credentials.Nonce,
				SignatureExpirationLedger: credentials.SignatureExpirationLedger,
				Address:                   credentials.Address,
				Invocation:                entry.RootInvocation,
			},
		}
	default:
		return errors.New("unknown kind of approval")
	}
	if credentials.SignatureExpirationLedger == 0 {
		return errors.New("the approval has no expiry")
	}
	address, err := credentials.Address.String()
	if err != nil {
		return err
	}
	raw, err := preimage.MarshalBinary()
	if err != nil {
		return err
	}
	payload := sha256.Sum256(raw)
	list, ok := credentials.Signature.GetVec()
	if !ok || list == nil || len(*list) != 1 {
		return errors.New("the approval is not signed")
	}
	fields, ok := (*list)[0].GetMap()
	if !ok || fields == nil || len(*fields) != 2 {
		return errors.New("the signature has the wrong shape")
	}
	signature, ok := (*fields)[1].Val.GetBytes()
	if !ok {
		return errors.New("the signature has the wrong shape")
	}
	public, ok := (*fields)[0].Val.GetBytes()
	if !ok {
		return errors.New("the signature has the wrong shape")
	}
	key, err := strkey.Encode(strkey.VersionByteAccountID, public)
	if err != nil {
		return err
	}
	if !s.counts(address, key) {
		return fmt.Errorf("%s does not sign for %s", key, address)
	}
	if err := keypair.MustParseAddress(key).Verify(payload[:], signature); err != nil {
		return fmt.Errorf("the approval of %s is wrong: %w", address, err)
	}
	return nil
}

func (s *Server) final() (any, error) {
	if s.FinalStatus == "" {
		return nil, errors.New("the server lost track of it")
	}
	meta, err := xdr.MarshalBase64(xdr.TransactionMeta{V: 3, V3: &xdr.TransactionMetaV3{
		SorobanMeta: &xdr.SorobanTransactionMeta{ReturnValue: s.Result},
	}})
	if err != nil {
		return nil, err
	}
	return map[string]any{"status": s.FinalStatus, "resultMetaXdr": meta}, nil
}

// CreatedBySender is the approval a real server records for creating a contract with a constructor.
func CreatedBySender(create xdr.CreateContractArgsV2) xdr.SorobanAuthorizationEntry {
	return xdr.SorobanAuthorizationEntry{
		Credentials: xdr.SorobanCredentials{Type: xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount},
		RootInvocation: xdr.SorobanAuthorizedInvocation{Function: xdr.SorobanAuthorizedFunction{
			Type:                   xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeCreateContractV2HostFn,
			CreateContractV2HostFn: &create,
		}},
	}
}
