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
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Changing the officers needs more people than any other call: the officer who sends it, a second
// officer, the reviewer and everyone who joins. A RotationFile goes round between them. It holds one
// approval for each person besides the sender, a line each, and nothing else.

const (
	// More people have to sign than for the other calls, so they get about three days.
	rotationValidLedgers = 3 * approvalValidLedgers
	rotateFunction       = "rotate_officers"
)

// RotationFile is a change of officers on its way round to be signed.
type RotationFile struct{ approvals []Approval }

// ParseRotationFile reads the text of one.
func ParseRotationFile(text string) (RotationFile, error) {
	var file RotationFile
	for _, line := range strings.Fields(text) {
		approval, err := ParseApproval(line)
		if err != nil {
			return RotationFile{}, errors.New("this is not a change of officers")
		}
		file.approvals = append(file.approvals, approval)
	}
	if len(file.approvals) == 0 {
		return RotationFile{}, errors.New("this is not a change of officers")
	}
	return file, nil
}

// Text is the change as it goes into a file.
func (f RotationFile) Text() (string, error) {
	lines := make([]string, len(f.approvals))
	for i, approval := range f.approvals {
		line, err := approval.Text()
		if err != nil {
			return "", err
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n"), nil
}

// Waiting is who has still to sign.
func (f RotationFile) Waiting() ([]string, error) {
	var waiting []string
	for _, approval := range f.approvals {
		address, err := approval.from()
		if err != nil {
			return nil, err
		}
		if !approval.Signed() {
			waiting = append(waiting, address)
		}
	}
	return waiting, nil
}

// InspectRotation says what a file is for. It refuses anything but one change of officers on this
// contract, the same in every line, asked once of each person.
func (c *Client) InspectRotation(f RotationFile) (contract.Rotation, error) {
	var none contract.Rotation
	rules, err := addressVal(c.rules)
	if err != nil {
		return none, err
	}
	var call *xdr.InvokeContractArgs
	var first []byte
	asked := map[string]bool{}
	for _, approval := range f.approvals {
		root := approval.entry.RootInvocation
		if root.Function.ContractFn == nil || len(root.SubInvocations) != 0 {
			return none, errors.New("the file permits more than one call")
		}
		encoded, err := root.Function.ContractFn.MarshalBinary()
		if err != nil {
			return none, err
		}
		if call == nil {
			call, first = root.Function.ContractFn, encoded
		} else if !bytes.Equal(encoded, first) {
			return none, errors.New("the lines of the file ask for different calls")
		}
		address, err := approval.from()
		if err != nil {
			return none, err
		}
		if asked[address] {
			return none, errors.New("the file asks the same person twice")
		}
		asked[address] = true
	}
	if call == nil {
		return none, errors.New("this is not a change of officers")
	}
	if id := call.ContractAddress.ContractId; id == nil || *id != *rules.Address.ContractId {
		return none, errors.New("the file is for another contract")
	}
	rotation, err := parseRotation(string(call.FunctionName), call.Args)
	if err != nil {
		return none, err
	}
	if asked[rotation.Officer] || !asked[rotation.Second] {
		return none, errors.New("the file does not ask the second officer")
	}
	return rotation, nil
}

// PrepareRotation writes out what everyone besides the first officer has to sign. It needs no key.
// The contract is asked first, so a list it would refuse fails here and not after everyone signed.
func (c *Client) PrepareRotation(ctx context.Context, rotation contract.Rotation) (RotationFile, error) {
	var none RotationFile
	if rotation.Officer == rotation.Second {
		return none, contract.ErrSecondOfficerNeeded
	}
	args, err := rotationArgs(rotation)
	if err != nil {
		return none, err
	}
	config, err := c.Config(ctx)
	if err != nil {
		return none, err
	}
	resp, err := c.askAs(ctx, rotation.Officer, rotateFunction, args)
	if err != nil {
		return none, err
	}
	entries, err := approvalsOf(resp)
	if err != nil {
		return none, err
	}
	var file RotationFile
	var asked []string
	for _, entry := range entries {
		if entry.Credentials.Type == xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
			continue
		}
		approval := Approval{entry}
		address, err := approval.from()
		if err != nil {
			return none, err
		}
		file.approvals = append(file.approvals, approval)
		asked = append(asked, address)
	}
	got, err := c.InspectRotation(file)
	if err != nil {
		return none, fmt.Errorf("%w: %w", ErrRefusedToSign, err)
	}
	if got.Officer != rotation.Officer || got.Second != rotation.Second || !slices.Equal(got.Officers, rotation.Officers) {
		return none, fmt.Errorf("%w: the RPC server asked for a different call", ErrRefusedToSign)
	}
	want := rotation.Signers(config)
	slices.Sort(want)
	slices.Sort(asked)
	if !slices.Equal(want, asked) {
		return none, fmt.Errorf("%w: the RPC server did not ask exactly the people this change needs", ErrRefusedToSign)
	}
	return file, nil
}

// SignRotation signs one person's line and leaves the others as they are. The key is that person's
// own, or a spare one on their account.
func (c *Client) SignRotation(ctx context.Context, f RotationFile, key *keypair.Full) (RotationFile, error) {
	var none RotationFile
	if _, err := c.InspectRotation(f); err != nil {
		return none, err
	}
	// Signed on a copy, so the caller's file is left as it was.
	text, err := f.Text()
	if err != nil {
		return none, err
	}
	signed, err := ParseRotationFile(text)
	if err != nil {
		return none, err
	}
	line, err := c.lineFor(ctx, signed, key)
	if err != nil {
		return none, err
	}
	latest, err := c.latestLedger(ctx)
	if err != nil {
		return none, err
	}
	if err := signEntry(&signed.approvals[line].entry, key, latest+rotationValidLedgers); err != nil {
		return none, err
	}
	return signed, nil
}

// lineFor is the line the key may sign: the one asking the key's own account, or else the only one
// asking an account that lists it. The network would refuse a wrong signature only after everyone
// else had signed, so it is checked here.
func (c *Client) lineFor(ctx context.Context, f RotationFile, key *keypair.Full) (int, error) {
	config, err := c.Config(ctx)
	if err != nil {
		return 0, err
	}
	addresses := make([]string, len(f.approvals))
	for i, approval := range f.approvals {
		if addresses[i], err = approval.from(); err != nil {
			return 0, err
		}
	}
	if i := slices.Index(addresses, key.Address()); i >= 0 {
		return i, c.maySign(ctx, key.Address(), key, config.Officers)
	}
	var found []int
	var refused error
	for i, address := range addresses {
		err := c.maySign(ctx, address, key, config.Officers)
		switch {
		case err == nil:
			found = append(found, i)
		case !errors.Is(err, errNotItsKey):
			refused = err
		}
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case len(found) > 1:
		return 0, errors.New("that key signs for more than one of the people asked; each has to use a key of their own")
	case refused != nil:
		return 0, refused
	}
	return 0, fmt.Errorf("this change does not ask %s to sign", key.Address())
}

// WithRotation is a writer that uses a file everyone else has signed.
func (w *Writer) WithRotation(f RotationFile) *Writer {
	with := *w
	with.given = f.approvals
	return &with
}

// RotateOfficers replaces the officers. The others sign either with keys given to the writer or in a
// file made elsewhere.
func (w *Writer) RotateOfficers(ctx context.Context, officer, second string, officers []string) error {
	if officer == second {
		return contract.ErrSecondOfficerNeeded
	}
	rotation := contract.Rotation{Officer: officer, Second: second, Officers: officers}
	args, err := rotationArgs(rotation)
	if err != nil {
		return err
	}
	var approve countersign
	if w.given != nil {
		approve = w.useGiven(w.given...)
	} else {
		config, err := w.client.Config(ctx)
		if err != nil {
			return err
		}
		approve = w.signHere(rotation.Signers(config)...)
	}
	_, err = w.invoke(ctx, officer, approve, rotateFunction, args...)
	return err
}

func rotationArgs(rotation contract.Rotation) ([]xdr.ScVal, error) {
	args, err := addresses(rotation.Officer, rotation.Second)
	if err != nil {
		return nil, err
	}
	officers, err := addresses(rotation.Officers...)
	if err != nil {
		return nil, err
	}
	list := xdr.ScVec(officers)
	pointer := &list
	return append(args, xdr.ScVal{Type: xdr.ScValTypeScvVec, Vec: &pointer}), nil
}

// parseRotation is the other direction, for arguments that came from someone else.
func parseRotation(function string, args []xdr.ScVal) (contract.Rotation, error) {
	var none, rotation contract.Rotation
	if function != rotateFunction || len(args) != 3 {
		return none, fmt.Errorf("the file is for %q, not a change of officers", function)
	}
	var err error
	if rotation.Officer, err = addressString(args[0]); err != nil {
		return none, fmt.Errorf("the file is malformed: %w", err)
	}
	if rotation.Second, err = addressString(args[1]); err != nil {
		return none, fmt.Errorf("the file is malformed: %w", err)
	}
	list, ok := args[2].GetVec()
	if !ok || list == nil {
		return none, errors.New("the file is malformed: the officers are missing")
	}
	for _, item := range *list {
		officer, err := addressString(item)
		if err != nil {
			return none, fmt.Errorf("the file is malformed: %w", err)
		}
		rotation.Officers = append(rotation.Officers, officer)
	}
	return rotation, nil
}
