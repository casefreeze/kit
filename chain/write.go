package chain

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/keypair"
	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

const (
	// The most one call may cost in resource fees. The RPC server quotes the fee, and a dishonest
	// one must not be able to empty an officer's account. This is a testnet figure: its storage
	// fees rose sharply in December 2026 and its XLM is free. Mainnet would need its own.
	maxResourceFee = 200 * 10_000_000 // 200 XLM in stroops
	// How long an approval stays good, in ledgers of about five seconds.
	approvalLedgers = 60
)

// Writer changes cases, signing with the keys it was given.
type Writer struct {
	client *Client
	keys   map[string]*keypair.Full
	// given is what the others signed elsewhere.
	given *Approval
}

// countersign fills in the approvals that people other than the sender have to give.
type countersign func(ctx context.Context, approvals []xdr.SorobanAuthorizationEntry, call xdr.InvokeContractArgs) error

var (
	_ contract.Freezer      = (*Writer)(nil)
	_ contract.Confirmer    = (*Writer)(nil)
	_ contract.Releaser     = (*Writer)(nil)
	_ contract.Decider      = (*Writer)(nil)
	_ contract.Appealer     = (*Writer)(nil)
	_ contract.LateReleaser = (*Writer)(nil)
	_ contract.HanderBack   = (*Writer)(nil)
	_ contract.Holder       = (*Writer)(nil)
	_ contract.HoldReleaser = (*Writer)(nil)
)

// Writer returns a writer that can sign for these keys.
func (c *Client) Writer(keys ...*keypair.Full) *Writer {
	w := &Writer{client: c, keys: map[string]*keypair.Full{}}
	for _, key := range keys {
		w.keys[key.Address()] = key
	}
	return w
}

// Freeze opens an emergency case on one officer's word.
func (w *Writer) Freeze(ctx context.Context, officer, holder string, reason contract.Fingerprint) (uint64, error) {
	args, err := addresses(officer, holder)
	if err != nil {
		return 0, err
	}
	result, err := w.invoke(ctx, officer, w.signHere(), "freeze", args[0], args[1], bytesVal(reason[:]))
	if err != nil {
		return 0, err
	}
	return caseNumber("freeze", result)
}

// FreezeWithOrder opens a case that does not run out. Both officers sign, the second either with a
// key given here or with an approval made elsewhere.
func (w *Writer) FreezeWithOrder(ctx context.Context, officer, second, holder string,
	reason, order contract.Fingerprint, court bool) (uint64, error) {
	if officer == second {
		return 0, contract.ErrSecondOfficerNeeded
	}
	result, err := w.joint(ctx, contract.OrderedFreeze{
		Officer: officer, Second: second, Holder: holder, Reason: reason, Order: order, Court: court,
	})
	if err != nil {
		return 0, err
	}
	return caseNumber("freeze_with_order", result)
}

// Confirm attaches an order to an emergency case. officer is not the one who opened it.
func (w *Writer) Confirm(ctx context.Context, officer string, id uint64, order contract.Fingerprint, court bool) error {
	args, err := addresses(officer)
	if err != nil {
		return err
	}
	_, err = w.invoke(ctx, officer, w.signHere(), "confirm", args[0], u64Val(id), bytesVal(order[:]), boolVal(court))
	return err
}

// Release closes a case. Both officers sign, as for FreezeWithOrder.
func (w *Writer) Release(ctx context.Context, officer, second string, id uint64) error {
	if officer == second {
		return contract.ErrSecondOfficerNeeded
	}
	_, err := w.joint(ctx, contract.Release{Officer: officer, Second: second, Case: id})
	return err
}

// HandBack gives the token back to its issuer. The second officer and the reviewer sign, as for
// FreezeWithOrder.
func (w *Writer) HandBack(ctx context.Context, officer, second string) error {
	if officer == second {
		return contract.ErrSecondOfficerNeeded
	}
	issuer, err := w.client.Issuer(ctx)
	if err != nil {
		return err
	}
	if err := w.client.canTakeBack(ctx, issuer); err != nil {
		return err
	}
	_, err = w.joint(ctx, contract.HandBack{Officer: officer, Second: second, Issuer: issuer})
	return err
}

// Appeal asks the reviewer to look at a case. It is signed with the holder's own key, so the holder
// has to be an account: a holder that is a contract approves in its own way.
func (w *Writer) Appeal(ctx context.Context, id uint64, appeal contract.Fingerprint) error {
	opened, err := w.client.Case(ctx, id)
	if err != nil {
		return err
	}
	if _, err := w.key(opened.Holder); err != nil {
		return fmt.Errorf("only the holder can appeal: %w", err)
	}
	_, err = w.invoke(ctx, opened.Holder, w.signHere(), "appeal", u64Val(id), bytesVal(appeal[:]))
	return err
}

// Hold records the issuer's hold on a holder who is under a case. It is signed by the issuer.
func (w *Writer) Hold(ctx context.Context, issuer, holder string, reason contract.Fingerprint) error {
	args, err := addresses(issuer, holder)
	if err != nil {
		return err
	}
	_, err = w.invoke(ctx, issuer, w.signHere(), "hold", args[0], args[1], bytesVal(reason[:]))
	return err
}

// ReleaseHeld ends a hold that is over. payer sends it and pays the fee.
func (w *Writer) ReleaseHeld(ctx context.Context, payer, holder string) error {
	args, err := addresses(holder)
	if err != nil {
		return err
	}
	_, err = w.invoke(ctx, payer, w.signHere(), "release_held", args[0])
	return err
}

// ReleaseExpired lifts a freeze that got no order in time. payer sends it and pays the fee.
func (w *Writer) ReleaseExpired(ctx context.Context, payer string, id uint64) error {
	_, err := w.invoke(ctx, payer, w.signHere(), "release_expired", u64Val(id))
	return err
}

// ReleaseUnanswered lifts a freeze whose appeal got no answer in time. payer sends it and pays the fee.
func (w *Writer) ReleaseUnanswered(ctx context.Context, payer string, id uint64) error {
	_, err := w.invoke(ctx, payer, w.signHere(), "release_unanswered", u64Val(id))
	return err
}

// Decide answers an appeal, with the reviewer's own key or a spare one on their account.
func (w *Writer) Decide(ctx context.Context, id uint64, upheld bool, decision contract.Fingerprint) error {
	config, err := w.client.Config(ctx)
	if err != nil {
		return err
	}
	key, err := w.keyFor(ctx, config.Reviewer, config.Officers)
	if err != nil {
		return fmt.Errorf("only the reviewer can decide: %w", err)
	}
	as := *w
	as.keys = map[string]*keypair.Full{config.Reviewer: key}
	_, err = as.invoke(ctx, config.Reviewer, as.signHere(), "decide", u64Val(id), boolVal(upheld), bytesVal(decision[:]))
	return err
}

// keyFor is the key given to the writer that can sign for the account.
func (w *Writer) keyFor(ctx context.Context, address string, officers []string) (*keypair.Full, error) {
	err := fmt.Errorf("no key was given for %s", address)
	// The account's own key first, then any other.
	candidates := slices.Collect(maps.Values(w.keys))
	if key, ok := w.keys[address]; ok {
		candidates = []*keypair.Full{key}
	}
	for _, key := range candidates {
		if err = w.client.maySign(ctx, address, key, officers); err == nil {
			return key, nil
		}
	}
	return nil, err
}

// joint makes a call that others have to agree to.
func (w *Writer) joint(ctx context.Context, call contract.JointCall) (protocol.GetTransactionResponse, error) {
	function, args, err := jointArgs(call)
	if err != nil {
		return protocol.GetTransactionResponse{}, err
	}
	first, _ := call.Officers()
	if w.given != nil {
		return w.invoke(ctx, first, w.useGiven(*w.given), function, args...)
	}
	approvers, err := w.client.approvers(ctx, call)
	if err != nil {
		return protocol.GetTransactionResponse{}, err
	}
	return w.invoke(ctx, first, w.signHere(approvers...), function, args...)
}

func (w *Writer) key(address string) (*keypair.Full, error) {
	key, ok := w.keys[address]
	if !ok {
		return nil, fmt.Errorf("no key was given for %s", address)
	}
	return key, nil
}

// signHere signs the approvals of these people with the keys given to the writer.
func (w *Writer) signHere(approvers ...string) countersign {
	return func(ctx context.Context, approvals []xdr.SorobanAuthorizationEntry, call xdr.InvokeContractArgs) error {
		signers := map[string]*keypair.Full{}
		for _, approver := range approvers {
			key, err := w.key(approver)
			if err != nil {
				return err
			}
			signers[approver] = key
		}
		latest, err := w.client.latestLedger(ctx)
		if err != nil {
			return err
		}
		return signApprovals(approvals, call, signers, latest+approvalLedgers)
	}
}

// invoke calls the rules contract and returns the finished transaction. The sender pays and signs
// it; approve fills in what others have to sign.
func (w *Writer) invoke(ctx context.Context, sender string, approve countersign, function string,
	args ...xdr.ScVal) (protocol.GetTransactionResponse, error) {
	var none protocol.GetTransactionResponse
	senderKey, err := w.key(sender)
	if err != nil {
		return none, err
	}
	call, err := w.client.rulesCall(function, args...)
	if err != nil {
		return none, err
	}
	return w.client.submit(ctx, signer{sender, senderKey}, w.client.rules, function, xdr.HostFunction{
		Type:           xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
		InvokeContract: &call,
	}, func(ctx context.Context, approvals []xdr.SorobanAuthorizationEntry) error {
		return approve(ctx, approvals, call)
	})
}

// approving checks what the RPC server says has to be approved, and signs what others than the sender have to.
type approving func(context.Context, []xdr.SorobanAuthorizationEntry) error

// submit runs one host function on the chain, signed with the sender's key.
func (c *Client) submit(ctx context.Context, sender signer, target, label string, function xdr.HostFunction,
	approve approving) (protocol.GetTransactionResponse, error) {
	sequence, op, err := c.assemble(ctx, sender.account, target, label, function, approve)
	if err != nil {
		return protocol.GetTransactionResponse{}, err
	}
	return c.send(ctx, sequence, sender, op)
}

// assemble makes one host function ready for the sender to sign. The first simulation says who has to
// approve. approve checks and signs that. The second simulation runs with the signatures, so it checks
// them and measures what the call will really cost.
func (c *Client) assemble(ctx context.Context, account, target, label string, function xdr.HostFunction,
	approve approving) (int64, *txnbuild.InvokeHostFunction, error) {
	op := &txnbuild.InvokeHostFunction{HostFunction: function}
	_, sequence, err := c.account(ctx, account)
	if err != nil {
		return 0, nil, err
	}
	first, err := c.simulateOp(ctx, target, account, sequence, label, op)
	if err != nil {
		return 0, nil, err
	}
	if op.Auth, err = approvalsOf(first); err != nil {
		return 0, nil, err
	}
	if err := approve(ctx, op.Auth); err != nil {
		return 0, nil, err
	}
	second, err := c.simulateOp(ctx, target, account, sequence, label, op)
	if err != nil {
		return 0, nil, err
	}
	if second.MinResourceFee > maxResourceFee {
		return 0, nil, fmt.Errorf("%w: the RPC server quoted a fee of %d stroops, more than the limit of %d",
			ErrRefusedToSign, second.MinResourceFee, maxResourceFee)
	}
	var data xdr.SorobanTransactionData
	if err := xdr.SafeUnmarshalBase64(second.TransactionDataXDR, &data); err != nil {
		return 0, nil, fmt.Errorf("%s: reading the simulation: %w", label, err)
	}
	// A little more than quoted, because the ledger may move on before this is included.
	data.ResourceFee = xdr.Int64(min(second.MinResourceFee*6/5, maxResourceFee))
	op.Ext = xdr.TransactionExt{V: 1, SorobanData: &data}
	return sequence, op, nil
}

// rulesCall is a call to the rules contract.
func (c *Client) rulesCall(function string, args ...xdr.ScVal) (xdr.InvokeContractArgs, error) {
	rules, err := addressVal(c.rules)
	if err != nil {
		return xdr.InvokeContractArgs{}, err
	}
	return xdr.InvokeContractArgs{ContractAddress: *rules.Address, FunctionName: xdr.ScSymbol(function), Args: args}, nil
}

func (c *Client) latestLedger(ctx context.Context) (uint32, error) {
	latest, err := c.rpc.GetLatestLedger(ctx)
	if err != nil {
		return 0, fmt.Errorf("asking the RPC server for the latest ledger: %w", err)
	}
	return latest.Sequence, nil
}

func (c *Client) simulateOp(ctx context.Context, target, source string, sequence int64, function string,
	op *txnbuild.InvokeHostFunction) (protocol.SimulateTransactionResponse, error) {
	var none protocol.SimulateTransactionResponse
	tx, err := txnbuild.NewTransaction(txnbuild.TransactionParams{
		SourceAccount:        &txnbuild.SimpleAccount{AccountID: source, Sequence: sequence},
		IncrementSequenceNum: true,
		Operations:           []txnbuild.Operation{op},
		BaseFee:              baseFee,
		Preconditions:        txnbuild.Preconditions{TimeBounds: txnbuild.NewInfiniteTimeout()},
	})
	if err != nil {
		return none, err
	}
	envelope, err := tx.Base64()
	if err != nil {
		return none, err
	}
	resp, err := c.rpc.SimulateTransaction(ctx, protocol.SimulateTransactionRequest{Transaction: envelope})
	if err != nil {
		return none, fmt.Errorf("%s: asking the RPC server: %w", function, err)
	}
	if resp.Error != "" {
		return none, c.refusal(ctx, target, function, resp.Error)
	}
	return resp, nil
}

func approvalsOf(resp protocol.SimulateTransactionResponse) ([]xdr.SorobanAuthorizationEntry, error) {
	if len(resp.Results) != 1 {
		return nil, errors.New("the RPC server did not say who has to approve")
	}
	// Some calls, such as uploading code, need nobody's approval.
	if resp.Results[0].AuthXDR == nil {
		return nil, nil
	}
	approvals := make([]xdr.SorobanAuthorizationEntry, len(*resp.Results[0].AuthXDR))
	for i, encoded := range *resp.Results[0].AuthXDR {
		if err := xdr.SafeUnmarshalBase64(encoded, &approvals[i]); err != nil {
			return nil, fmt.Errorf("reading the approvals: %w", err)
		}
	}
	return approvals, nil
}

// returnValue is what the contract returned, taken from the finished transaction and not from the
// simulation: another case may have been opened in between.
func returnValue(result protocol.GetTransactionResponse) (xdr.ScVal, error) {
	var none xdr.ScVal
	var meta xdr.TransactionMeta
	if err := xdr.SafeUnmarshalBase64(result.ResultMetaXDR, &meta); err != nil {
		return none, fmt.Errorf("the call went through, but its result could not be read: %w", err)
	}
	if meta.V3 != nil && meta.V3.SorobanMeta != nil {
		return meta.V3.SorobanMeta.ReturnValue, nil
	}
	if meta.V4 != nil && meta.V4.SorobanMeta != nil && meta.V4.SorobanMeta.ReturnValue != nil {
		return *meta.V4.SorobanMeta.ReturnValue, nil
	}
	return none, errors.New("the call went through, but its result carries no return value")
}

func caseNumber(function string, result protocol.GetTransactionResponse) (uint64, error) {
	v, err := returnValue(result)
	if err != nil {
		return 0, err
	}
	n, ok := v.GetU64()
	if !ok {
		return 0, fmt.Errorf("%s went through, but returned %s instead of a case number", function, v.Type)
	}
	return uint64(n), nil
}

func addresses(in ...string) ([]xdr.ScVal, error) {
	out := make([]xdr.ScVal, len(in))
	for i, address := range in {
		v, err := addressVal(address)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", address, err)
		}
		out[i] = v
	}
	return out, nil
}
