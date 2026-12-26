package chain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// An ordered freeze needs two officers, who should not have to share a computer. An Approval is what
// passes between them: the first prepares it without any key, the second signs it on their own
// machine, and the first sends the freeze with it. It holds exactly what gets signed and nothing
// else, so there is no description beside it that could say something different.

// approvalValidLedgers is how long a signed approval stays good: about a day.
const approvalValidLedgers = 17_280

// Approval is the second officer's part of one ordered freeze.
type Approval struct {
	entry xdr.SorobanAuthorizationEntry
}

// ParseApproval reads the text of an approval.
func ParseApproval(text string) (Approval, error) {
	var a Approval
	if err := xdr.SafeUnmarshalBase64(strings.TrimSpace(text), &a.entry); err != nil {
		return Approval{}, errors.New("this is not an approval")
	}
	if _, err := addressCredentials(&a.entry); err != nil {
		return Approval{}, errors.New("this is not an approval")
	}
	return a, nil
}

// Text is the approval as it goes into a file.
func (a Approval) Text() (string, error) { return xdr.MarshalBase64(a.entry) }

// Signed says whether the second officer has signed.
func (a Approval) Signed() bool {
	credentials, err := addressCredentials(&a.entry)
	return err == nil && credentials.Signature.Type != xdr.ScValTypeScvVoid
}

// Inspect says which freeze an approval is for. It refuses anything that is not an ordered freeze on
// this contract, asked of that freeze's own second officer.
func (c *Client) Inspect(a Approval) (contract.OrderedFreeze, error) {
	var none contract.OrderedFreeze
	root := a.entry.RootInvocation
	call := root.Function.ContractFn
	if call == nil || len(root.SubInvocations) != 0 {
		return none, errors.New("the approval permits more than one freeze")
	}
	rules, err := addressVal(c.rules)
	if err != nil {
		return none, err
	}
	if id := call.ContractAddress.ContractId; id == nil || *id != *rules.Address.ContractId {
		other, err := call.ContractAddress.String()
		if err != nil {
			return none, fmt.Errorf("the approval is malformed: %w", err)
		}
		return none, fmt.Errorf("the approval is for another contract (%s)", other)
	}
	if call.FunctionName != "freeze_with_order" || len(call.Args) != 6 {
		return none, fmt.Errorf("the approval is for %q, not an ordered freeze", call.FunctionName)
	}

	var freeze contract.OrderedFreeze
	for i, into := range []*string{&freeze.Officer, &freeze.Second, &freeze.Holder} {
		if *into, err = addressString(call.Args[i]); err != nil {
			return none, fmt.Errorf("the approval is malformed: %w", err)
		}
	}
	for i, into := range []*contract.Fingerprint{&freeze.Reason, &freeze.Order} {
		b, ok := call.Args[3+i].GetBytes()
		if !ok || len(b) != len(into) {
			return none, errors.New("the approval is malformed: a fingerprint is missing")
		}
		copy(into[:], b)
	}
	court, ok := call.Args[5].GetB()
	if !ok {
		return none, errors.New("the approval is malformed: the court mark is missing")
	}
	freeze.Court = court

	credentials, err := addressCredentials(&a.entry)
	if err != nil {
		return none, err
	}
	asked, err := credentials.Address.String()
	if err != nil {
		return none, err
	}
	if asked != freeze.Second || freeze.Officer == freeze.Second {
		return none, errors.New("the approval is not asked of a second officer")
	}
	return freeze, nil
}

// PrepareApproval writes out what the second officer has to sign. It needs no key. The contract is
// asked first, so a freeze it would refuse fails here and not after both have worked on it.
func (c *Client) PrepareApproval(ctx context.Context, freeze contract.OrderedFreeze) (Approval, error) {
	var none Approval
	if freeze.Officer == freeze.Second {
		return none, contract.ErrSecondOfficerNeeded
	}
	args, err := orderedArgs(freeze)
	if err != nil {
		return none, err
	}
	call, err := c.rulesCall("freeze_with_order", args...)
	if err != nil {
		return none, err
	}
	resp, err := c.simulateOp(ctx, freeze.Officer, 0, "freeze_with_order", &txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract, InvokeContract: &call},
	})
	if err != nil {
		return none, err
	}
	approvals, err := approvalsOf(resp)
	if err != nil {
		return none, err
	}
	for _, entry := range approvals {
		if entry.Credentials.Type == xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
			continue
		}
		approval := Approval{entry}
		got, err := c.Inspect(approval)
		if err != nil {
			return none, fmt.Errorf("%w: %w", ErrRefusedToSign, err)
		}
		if got != freeze {
			return none, fmt.Errorf("%w: the RPC server asked for a different freeze", ErrRefusedToSign)
		}
		return approval, nil
	}
	return none, errors.New("the contract did not ask for a second officer")
}

// SignApproval signs as the second officer. The signature is good for about a day.
func (c *Client) SignApproval(ctx context.Context, a Approval, second *keypair.Full) (Approval, error) {
	var none Approval
	freeze, err := c.Inspect(a)
	if err != nil {
		return none, err
	}
	if second.Address() != freeze.Second {
		return none, fmt.Errorf("this asks %s to approve, and the key is for %s", freeze.Second, second.Address())
	}
	latest, err := c.latestLedger(ctx)
	if err != nil {
		return none, err
	}
	// Signed on a copy, so the caller's approval is left as it was.
	text, err := a.Text()
	if err != nil {
		return none, err
	}
	signed, err := ParseApproval(text)
	if err != nil {
		return none, err
	}
	if err := signEntry(&signed.entry, second, latest+approvalValidLedgers); err != nil {
		return none, err
	}
	return signed, nil
}

// WithApproval is a writer that uses an approval the second officer signed elsewhere.
func (w *Writer) WithApproval(a Approval) *Writer {
	with := *w
	with.given = &a
	return &with
}

// useGiven puts the signed approval in the place the contract asks the second officer for one.
func (w *Writer) useGiven(a Approval) countersign {
	return func(ctx context.Context, approvals []xdr.SorobanAuthorizationEntry, call xdr.InvokeContractArgs) error {
		if !a.Signed() {
			return errors.New("the second officer has not signed the approval")
		}
		given, err := addressCredentials(&a.entry)
		if err != nil {
			return err
		}
		latest, err := w.client.latestLedger(ctx)
		if err != nil {
			return err
		}
		if uint32(given.SignatureExpirationLedger) <= latest {
			return errors.New("the approval has run out; prepare a new one")
		}
		want, err := call.MarshalBinary()
		if err != nil {
			return err
		}
		root := a.entry.RootInvocation
		if root.Function.ContractFn == nil || len(root.SubInvocations) != 0 {
			return errors.New("the approval permits more than one freeze")
		}
		got, err := root.Function.ContractFn.MarshalBinary()
		if err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			return errors.New("the approval is for a different freeze")
		}

		used := false
		for i := range approvals {
			if approvals[i].Credentials.Type == xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
				continue
			}
			asked, err := addressCredentials(&approvals[i])
			if err != nil {
				return err
			}
			if used || !asked.Address.Equals(given.Address) {
				return errors.New("the contract asks for an approval that was not given")
			}
			approvals[i] = a.entry
			used = true
		}
		if !used {
			return errors.New("the contract did not ask for the approval that was given")
		}
		return nil
	}
}

func orderedArgs(f contract.OrderedFreeze) ([]xdr.ScVal, error) {
	args, err := addresses(f.Officer, f.Second, f.Holder)
	if err != nil {
		return nil, err
	}
	return append(args, bytesVal(f.Reason[:]), bytesVal(f.Order[:]), boolVal(f.Court)), nil
}
