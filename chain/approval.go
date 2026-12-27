package chain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/keypair"
	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// An ordered freeze and a release need two officers, and handing the token back needs the reviewer
// too. They should not have to share a computer. An Approval is what passes between them: the first
// officer prepares it without any key, the others sign it on their own machines, one after another,
// and the first sends the call with it. It holds exactly what gets signed and nothing else, so there
// is no description beside it that could say something different.

const (
	// approvalValidLedgers is how long a signature on a freeze or a release stays good: about a day.
	approvalValidLedgers = 17_280
	// handBackValidLedgers is the same for a hand-back, which has to reach one person more, who does
	// not work with the officers: about three days.
	handBackValidLedgers = 3 * approvalValidLedgers
)

// Approval is what everyone but the first officer signs for one call: an entry for each of them.
type Approval struct {
	entries []xdr.SorobanAuthorizationEntry
}

// ParseApproval reads the text of an approval: a line for each person asked.
func ParseApproval(text string) (Approval, error) {
	var a Approval
	for _, line := range strings.Fields(text) {
		var entry xdr.SorobanAuthorizationEntry
		if err := xdr.SafeUnmarshalBase64(line, &entry); err != nil {
			return Approval{}, errors.New("this is not an approval")
		}
		if _, err := addressCredentials(&entry); err != nil {
			return Approval{}, errors.New("this is not an approval")
		}
		a.entries = append(a.entries, entry)
	}
	if len(a.entries) == 0 {
		return Approval{}, errors.New("this is not an approval")
	}
	return a, nil
}

// Text is the approval as it goes into a file.
func (a Approval) Text() (string, error) {
	lines := make([]string, len(a.entries))
	for i, entry := range a.entries {
		line, err := xdr.MarshalBase64(entry)
		if err != nil {
			return "", err
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n"), nil
}

// asked is who has to sign, in the order of the entries.
func (a Approval) asked() ([]string, error) {
	people := make([]string, len(a.entries))
	for i := range a.entries {
		credentials, err := addressCredentials(&a.entries[i])
		if err != nil {
			return nil, err
		}
		if people[i], err = credentials.Address.String(); err != nil {
			return nil, err
		}
	}
	return people, nil
}

// Waiting is who has still to sign.
func (a Approval) Waiting() ([]string, error) {
	people, err := a.asked()
	if err != nil {
		return nil, err
	}
	var waiting []string
	for i := range a.entries {
		if credentials, _ := addressCredentials(&a.entries[i]); credentials.Signature.Type == xdr.ScValTypeScvVoid {
			waiting = append(waiting, people[i])
		}
	}
	return waiting, nil
}

// Inspect says what an approval is for. It refuses anything that is not one ordered freeze, release
// or hand-back on this contract, asked of exactly the people that call needs.
func (c *Client) Inspect(ctx context.Context, a Approval) (contract.JointCall, error) {
	call, err := a.call()
	if err != nil {
		return nil, err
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
	if back, ok := joint.(contract.HandBack); ok {
		issuer, err := c.Issuer(ctx)
		if err != nil {
			return nil, err
		}
		if back.Issuer != issuer {
			return nil, fmt.Errorf("this would give the token to %s, which is not its issuer (%s)", back.Issuer, issuer)
		}
	}

	asked, err := a.asked()
	if err != nil {
		return nil, err
	}
	if first, second := joint.Officers(); first == second || !slices.Contains(asked, second) {
		return nil, errors.New("the approval is not asked of a second officer")
	}
	want, err := c.approvers(ctx, joint)
	if err != nil {
		return nil, err
	}
	slices.Sort(asked)
	slices.Sort(want)
	if !slices.Equal(asked, want) {
		return nil, errors.New("the approval is not asked of exactly the people this call needs")
	}
	return joint, nil
}

// call is the one call that every entry of the approval permits.
func (a Approval) call() (*xdr.InvokeContractArgs, error) {
	var call *xdr.InvokeContractArgs
	var first []byte
	for _, entry := range a.entries {
		root := entry.RootInvocation
		if root.Function.ContractFn == nil || len(root.SubInvocations) != 0 {
			return nil, errors.New("the approval permits more than one call")
		}
		encoded, err := root.Function.ContractFn.MarshalBinary()
		if err != nil {
			return nil, err
		}
		if call == nil {
			call, first = root.Function.ContractFn, encoded
		} else if !bytes.Equal(encoded, first) {
			return nil, errors.New("the approval permits more than one call")
		}
	}
	if call == nil {
		return nil, errors.New("this is not an approval")
	}
	return call, nil
}

// approvers is who has to sign a call besides the officer who sends it.
func (c *Client) approvers(ctx context.Context, joint contract.JointCall) ([]string, error) {
	_, second := joint.Officers()
	if _, ok := joint.(contract.HandBack); !ok {
		return []string{second}, nil
	}
	config, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	return []string{second, config.Reviewer}, nil
}

// PrepareApproval writes out what the others have to sign. It needs no key. The contract is
// asked first, so a call it would refuse fails here and not after both have worked on it.
func (c *Client) PrepareApproval(ctx context.Context, joint contract.JointCall) (Approval, error) {
	var none Approval
	first, second := joint.Officers()
	if first == second {
		return none, contract.ErrSecondOfficerNeeded
	}
	if back, ok := joint.(contract.HandBack); ok {
		if err := c.canTakeBack(ctx, back.Issuer); err != nil {
			return none, err
		}
	}
	resp, err := c.ask(ctx, joint)
	if err != nil {
		return none, err
	}
	entries, err := approvalsOf(resp)
	if err != nil {
		return none, err
	}
	var approval Approval
	for _, entry := range entries {
		if entry.Credentials.Type != xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
			approval.entries = append(approval.entries, entry)
		}
	}
	if len(approval.entries) == 0 {
		return none, errors.New("the contract did not ask for a second officer")
	}
	got, err := c.Inspect(ctx, approval)
	if err != nil {
		return none, fmt.Errorf("%w: %w", ErrRefusedToSign, err)
	}
	if got != joint {
		return none, fmt.Errorf("%w: the RPC server asked for a different call", ErrRefusedToSign)
	}
	return approval, nil
}

// canTakeBack refuses an issuer nobody can sign for: the token would be out of everyone's reach for good.
func (c *Client) canTakeBack(ctx context.Context, issuer string) error {
	state, err := c.Account(ctx, issuer)
	if err != nil {
		return err
	}
	if state.Locked() {
		return fmt.Errorf("nobody can sign for the issuer's account %s, so nobody could ever run the token again", issuer)
	}
	return nil
}

// ask simulates a call of two officers, so the contract can refuse it before anyone signs.
func (c *Client) ask(ctx context.Context, joint contract.JointCall) (protocol.SimulateTransactionResponse, error) {
	var none protocol.SimulateTransactionResponse
	function, args, err := jointArgs(joint)
	if err != nil {
		return none, err
	}
	call, err := c.rulesCall(function, args...)
	if err != nil {
		return none, err
	}
	first, _ := joint.Officers()
	return c.simulateOp(ctx, c.rules, first, 0, function, &txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract, InvokeContract: &call},
	})
}

// SignApproval signs for the one person asked whose key this is, and leaves the others' entries as
// they are.
func (c *Client) SignApproval(ctx context.Context, a Approval, key *keypair.Full) (Approval, error) {
	var none Approval
	joint, err := c.Inspect(ctx, a)
	if err != nil {
		return none, err
	}
	place, err := c.placeFor(ctx, a, joint, key)
	if err != nil {
		return none, err
	}
	valid := uint32(approvalValidLedgers)
	if _, ok := joint.(contract.HandBack); ok {
		valid = handBackValidLedgers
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
	if err := signEntry(&signed.entries[place], key, latest+valid); err != nil {
		return none, err
	}
	return signed, nil
}

// placeFor is the entry this key may sign. An officer signs with their own key. The reviewer may use
// a spare one on their account; the network would refuse a wrong key only after everyone had signed,
// so that is checked here.
func (c *Client) placeFor(ctx context.Context, a Approval, joint contract.JointCall, key *keypair.Full) (int, error) {
	asked, err := a.asked()
	if err != nil {
		return 0, err
	}
	_, second := joint.Officers()
	if key.Address() == second {
		return slices.Index(asked, second), nil
	}
	if _, ok := joint.(contract.HandBack); ok {
		config, err := c.Config(ctx)
		if err != nil {
			return 0, err
		}
		if err := c.maySign(ctx, config.Reviewer, key, config.Officers); err != nil {
			return 0, fmt.Errorf("only the second officer and the reviewer sign this: %w", err)
		}
		return slices.Index(asked, config.Reviewer), nil
	}
	return 0, fmt.Errorf("this asks %s to approve, and the key is for %s", second, key.Address())
}

// WithApproval is a writer that uses an approval the others signed elsewhere.
func (w *Writer) WithApproval(a Approval) *Writer {
	with := *w
	with.given = &a
	return &with
}

// useGiven puts each signed entry in the place where the contract asks that person for one.
func (w *Writer) useGiven(a Approval) countersign {
	return func(ctx context.Context, approvals []xdr.SorobanAuthorizationEntry, call xdr.InvokeContractArgs) error {
		waiting, err := a.Waiting()
		if err != nil {
			return err
		}
		if len(waiting) > 0 {
			return fmt.Errorf("%s has not signed the approval", strings.Join(waiting, " and "))
		}
		given, err := a.asked()
		if err != nil {
			return err
		}
		latest, err := w.client.latestLedger(ctx)
		if err != nil {
			return err
		}
		for i := range a.entries {
			credentials, err := addressCredentials(&a.entries[i])
			if err != nil {
				return err
			}
			if uint32(credentials.SignatureExpirationLedger) <= latest {
				return errors.New("the approval has run out; prepare a new one")
			}
		}
		want, err := call.MarshalBinary()
		if err != nil {
			return err
		}
		permitted, err := a.call()
		if err != nil {
			return err
		}
		got, err := permitted.MarshalBinary()
		if err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			return errors.New("the approval is for a different call")
		}

		used := map[int]bool{}
		for i := range approvals {
			if approvals[i].Credentials.Type == xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
				continue
			}
			asked, err := addressCredentials(&approvals[i])
			if err != nil {
				return err
			}
			address, err := asked.Address.String()
			if err != nil {
				return err
			}
			from := slices.Index(given, address)
			if from < 0 || used[from] {
				return errors.New("the contract asks for an approval that was not given")
			}
			approvals[i] = a.entries[from]
			used[from] = true
		}
		if len(used) != len(given) {
			return errors.New("the contract did not ask for the approval that was given")
		}
		return nil
	}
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
	case contract.HandBack:
		args, err := addresses(call.Officer, call.Second, call.Issuer)
		return "hand_back", args, err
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
	case function == "hand_back" && len(args) == 3:
		var back contract.HandBack
		var err error
		for i, into := range []*string{&back.Officer, &back.Second, &back.Issuer} {
			if *into, err = addressString(args[i]); err != nil {
				return nil, fmt.Errorf("the approval is malformed: %w", err)
			}
		}
		return back, nil
	default:
		return nil, fmt.Errorf("the approval is for %q, which is not a call two officers approve here", function)
	}
}
