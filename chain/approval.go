package chain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/keypair"
	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// An ordered freeze, a release and a clawback need two officers, who should not have to share a computer. An
// Approval is what passes between them: the first prepares it without any key, the second signs it
// on their own machine, and the first sends the call with it. It holds exactly what gets signed and nothing
// else, so there is no description beside it that could say something different.

// approvalValidLedgers is how long a signed approval stays good: about a day.
const approvalValidLedgers = 17_280

// Approval is the second officer's part of one call.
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

// Inspect says what an approval is for. It refuses anything that is not an ordered freeze, a
// release or a clawback on this contract, asked of that call's own second officer.
func (c *Client) Inspect(a Approval) (contract.JointCall, error) {
	root := a.entry.RootInvocation
	call := root.Function.ContractFn
	if call == nil || len(root.SubInvocations) != 0 {
		return nil, errors.New("the approval permits more than one call")
	}
	rules, err := addressVal(c.rules)
	if err != nil {
		return nil, err
	}
	if id := call.ContractAddress.ContractId; id == nil || *id != *rules.Address.ContractId {
		other, err := call.ContractAddress.String()
		if err != nil {
			return nil, fmt.Errorf("the approval is malformed: %w", err)
		}
		return nil, fmt.Errorf("the approval is for another contract (%s)", other)
	}
	joint, err := parseJoint(string(call.FunctionName), call.Args)
	if err != nil {
		return nil, err
	}

	credentials, err := addressCredentials(&a.entry)
	if err != nil {
		return nil, err
	}
	asked, err := credentials.Address.String()
	if err != nil {
		return nil, err
	}
	if first, second := joint.Officers(); asked != second || first == second {
		return nil, errors.New("the approval is not asked of a second officer")
	}
	return joint, nil
}

// PrepareApproval writes out what the second officer has to sign. It needs no key. The contract is
// asked first, so a call it would refuse fails here and not after both have worked on it.
func (c *Client) PrepareApproval(ctx context.Context, joint contract.JointCall) (Approval, error) {
	var none Approval
	first, second := joint.Officers()
	if first == second {
		return none, contract.ErrSecondOfficerNeeded
	}
	resp, err := c.ask(ctx, joint)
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
		if got != joint {
			return none, fmt.Errorf("%w: the RPC server asked for a different call", ErrRefusedToSign)
		}
		return approval, nil
	}
	return none, errors.New("the contract did not ask for a second officer")
}

// CheckClawback asks the contract whether it would allow this. Nothing is signed or sent.
func (c *Client) CheckClawback(ctx context.Context, call contract.Clawback) error {
	_, err := c.ask(ctx, call)
	return err
}

// ask simulates a call of two officers, so the contract can refuse it before anyone signs.
func (c *Client) ask(ctx context.Context, joint contract.JointCall) (protocol.SimulateTransactionResponse, error) {
	var none protocol.SimulateTransactionResponse
	function, args, err := jointArgs(joint)
	if err != nil {
		return none, err
	}
	first, _ := joint.Officers()
	return c.askAs(ctx, first, function, args)
}

// askAs simulates a call to the rules contract as its sender, without signing anything.
func (c *Client) askAs(ctx context.Context, sender, function string, args []xdr.ScVal) (protocol.SimulateTransactionResponse, error) {
	var none protocol.SimulateTransactionResponse
	call, err := c.rulesCall(function, args...)
	if err != nil {
		return none, err
	}
	return c.simulateOp(ctx, c.rules, sender, 0, function, &txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract, InvokeContract: &call},
	})
}

// SignApproval signs as the second officer. The signature is good for about a day.
func (c *Client) SignApproval(ctx context.Context, a Approval, second *keypair.Full) (Approval, error) {
	var none Approval
	joint, err := c.Inspect(a)
	if err != nil {
		return none, err
	}
	if _, asked := joint.Officers(); second.Address() != asked {
		return none, fmt.Errorf("this asks %s to approve, and the key is for %s", asked, second.Address())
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
	with.given = []Approval{a}
	return &with
}

// useGiven puts each signed approval in the place the contract asks that person for one. Every
// approval the contract asks for must have been given, and every one given must be asked for.
func (w *Writer) useGiven(given ...Approval) countersign {
	return func(ctx context.Context, approvals []xdr.SorobanAuthorizationEntry, call xdr.InvokeContractArgs) error {
		latest, err := w.client.latestLedger(ctx)
		if err != nil {
			return err
		}
		want, err := call.MarshalBinary()
		if err != nil {
			return err
		}
		waiting := map[string]xdr.SorobanAuthorizationEntry{}
		for _, a := range given {
			address, err := a.from()
			if err != nil {
				return err
			}
			if !a.Signed() {
				return fmt.Errorf("%s has not signed the approval", address)
			}
			credentials, err := addressCredentials(&a.entry)
			if err != nil {
				return err
			}
			if uint32(credentials.SignatureExpirationLedger) <= latest {
				return errors.New("the approval has run out; prepare a new one")
			}
			root := a.entry.RootInvocation
			if root.Function.ContractFn == nil || len(root.SubInvocations) != 0 {
				return errors.New("the approval permits more than one call")
			}
			got, err := root.Function.ContractFn.MarshalBinary()
			if err != nil {
				return err
			}
			if !bytes.Equal(got, want) {
				return errors.New("the approval is for a different call")
			}
			waiting[address] = a.entry
		}

		for i := range approvals {
			if approvals[i].Credentials.Type == xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
				continue
			}
			asked, err := (Approval{approvals[i]}).from()
			if err != nil {
				return err
			}
			entry, ok := waiting[asked]
			if !ok {
				return errors.New("the contract asks for an approval that was not given")
			}
			approvals[i] = entry
			delete(waiting, asked)
		}
		if len(waiting) != 0 {
			return errors.New("the contract did not ask for the approval that was given")
		}
		return nil
	}
}

// from is the account an approval is asked of.
func (a Approval) from() (string, error) {
	credentials, err := addressCredentials(&a.entry)
	if err != nil {
		return "", err
	}
	return credentials.Address.String()
}

// jointArgs is the contract function and arguments of a call two officers make.
func jointArgs(joint contract.JointCall) (string, []xdr.ScVal, error) {
	switch call := joint.(type) {
	case contract.OrderedFreeze:
		args, err := addresses(call.Officer, call.Second, call.Holder)
		if err != nil {
			return "", nil, err
		}
		return "freeze_with_order", append(args, bytesVal(call.Reason[:]), bytesVal(call.Order[:]), boolVal(call.Court)), nil
	case contract.Release:
		args, err := addresses(call.Officer, call.Second)
		if err != nil {
			return "", nil, err
		}
		return "release", append(args, u64Val(call.Case)), nil
	case contract.Clawback:
		args, err := addresses(call.Officer, call.Second)
		if err != nil {
			return "", nil, err
		}
		if call.Amount <= 0 {
			return "", nil, contract.ErrBadAmount
		}
		return "clawback", append(args, u64Val(call.Case), amountVal(call.Amount)), nil
	default:
		return "", nil, fmt.Errorf("two officers cannot approve a %T", joint)
	}
}

// parseJoint is the other direction, for arguments that came from someone else.
func parseJoint(function string, args []xdr.ScVal) (contract.JointCall, error) {
	switch {
	case function == "freeze_with_order" && len(args) == 6:
		var freeze contract.OrderedFreeze
		var err error
		for i, into := range []*string{&freeze.Officer, &freeze.Second, &freeze.Holder} {
			if *into, err = addressString(args[i]); err != nil {
				return nil, fmt.Errorf("the approval is malformed: %w", err)
			}
		}
		for i, into := range []*contract.Fingerprint{&freeze.Reason, &freeze.Order} {
			b, ok := args[3+i].GetBytes()
			if !ok || len(b) != len(into) {
				return nil, errors.New("the approval is malformed: a fingerprint is missing")
			}
			copy(into[:], b)
		}
		court, ok := args[5].GetB()
		if !ok {
			return nil, errors.New("the approval is malformed: the court mark is missing")
		}
		freeze.Court = court
		return freeze, nil
	case function == "release" && len(args) == 3:
		var release contract.Release
		var err error
		for i, into := range []*string{&release.Officer, &release.Second} {
			if *into, err = addressString(args[i]); err != nil {
				return nil, fmt.Errorf("the approval is malformed: %w", err)
			}
		}
		id, ok := args[2].GetU64()
		if !ok {
			return nil, errors.New("the approval is malformed: the case number is missing")
		}
		release.Case = uint64(id)
		return release, nil
	case function == "clawback" && len(args) == 4:
		var take contract.Clawback
		var err error
		for i, into := range []*string{&take.Officer, &take.Second} {
			if *into, err = addressString(args[i]); err != nil {
				return nil, fmt.Errorf("the approval is malformed: %w", err)
			}
		}
		id, ok := args[2].GetU64()
		if !ok {
			return nil, errors.New("the approval is malformed: the case number is missing")
		}
		take.Case = uint64(id)
		if take.Amount, ok = amountOf(args[3]); !ok || take.Amount == 0 {
			return nil, errors.New("the approval is malformed: the amount is missing")
		}
		return take, nil
	default:
		return nil, fmt.Errorf("the approval is for %q, which is not a call two officers approve here", function)
	}
}
