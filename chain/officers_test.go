package chain

import (
	"slices"
	"strings"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// rotating is a contract whose second officer leaves and whom a new officer joins.
type rotating struct {
	one, two, reviewer, joiner *keypair.Full
	rotation                   contract.Rotation
	client                     *Client
	server                     *fakerpc.Server
}

func newRotating(t *testing.T) *rotating {
	r := &rotating{one: keypair.MustRandom(), two: keypair.MustRandom(),
		reviewer: keypair.MustRandom(), joiner: keypair.MustRandom()}
	config := fakerpc.Config()
	config["officers"] = fakerpc.List(fakerpc.Address(r.one.Address()), fakerpc.Address(r.two.Address()))
	config["reviewer"] = fakerpc.Address(r.reviewer.Address())
	r.client, r.server = reads(t, map[string]xdr.ScVal{
		"config":          fakerpc.Struct(config),
		"rotate_officers": fakerpc.Void(),
	})
	for _, person := range []*keypair.Full{r.one, r.two, r.reviewer, r.joiner} {
		r.server.Accounts[person.Address()] = true
	}
	r.server.Approvals = fakerpc.ForRotation(r.reviewer.Address(), r.one.Address(), r.two.Address())
	r.rotation = contract.Rotation{Officer: r.one.Address(), Second: r.two.Address(),
		Officers: []string{r.one.Address(), r.joiner.Address()}}
	return r
}

func (r *rotating) prepare(t *testing.T) RotationFile {
	t.Helper()
	file, err := r.client.PrepareRotation(ctx, r.rotation)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

// pass is what happens to the file between two computers.
func pass(t *testing.T, f RotationFile) RotationFile {
	t.Helper()
	text, err := f.Text()
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseRotationFile(text + "\n")
	if err != nil {
		t.Fatal(err)
	}
	return back
}

// signedBy passes the file round these people, each signing on their own computer.
func (r *rotating) signedBy(t *testing.T, f RotationFile, people ...*keypair.Full) RotationFile {
	t.Helper()
	for _, person := range people {
		signed, err := r.client.SignRotation(ctx, pass(t, f), person)
		if err != nil {
			t.Fatal(err)
		}
		f = signed
	}
	return f
}

func (r *rotating) send(t *testing.T, f RotationFile) error {
	t.Helper()
	return r.client.Writer(r.one).WithRotation(pass(t, f)).
		RotateOfficers(ctx, r.rotation.Officer, r.rotation.Second, r.rotation.Officers)
}

func waiting(t *testing.T, f RotationFile) []string {
	t.Helper()
	list, err := f.Waiting()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestChangingTheOfficersAcrossComputers(t *testing.T) {
	r := newRotating(t)
	file := r.prepare(t)
	want := []string{r.two.Address(), r.reviewer.Address(), r.joiner.Address()}
	if got := waiting(t, file); !slices.Equal(got, want) {
		t.Fatalf("waiting for %v, want %v", got, want)
	}
	asked, err := r.client.InspectRotation(pass(t, file))
	if err != nil || asked.Officer != r.rotation.Officer || asked.Second != r.rotation.Second ||
		!slices.Equal(asked.Officers, r.rotation.Officers) {
		t.Fatalf("got %+v, %v", asked, err)
	}

	// The order people sign in does not matter, and signing leaves the file given alone.
	signed := r.signedBy(t, file, r.joiner, r.two)
	if got := waiting(t, signed); !slices.Equal(got, []string{r.reviewer.Address()}) {
		t.Fatalf("waiting for %v", got)
	}
	if len(waiting(t, file)) != 3 {
		t.Fatal("signing changed the original")
	}
	signed = r.signedBy(t, signed, r.reviewer)
	if expires := signed.approvals[0].entry.Credentials.Address.SignatureExpirationLedger; expires != 1+3*17_280 {
		t.Errorf("good until ledger %d, want about three days", expires)
	}

	// The first officer's computer has no other key. The fake checks every signature.
	if err := r.send(t, signed); err != nil {
		t.Fatal(err)
	}
	if len(r.server.Sent) != 1 {
		t.Fatalf("%d sent", len(r.server.Sent))
	}
	call := r.server.Sent[0].Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
	sent, err := parseRotation(string(call.FunctionName), call.Args)
	if err != nil || !slices.Equal(sent.Officers, r.rotation.Officers) {
		t.Fatalf("sent %+v, %v", sent, err)
	}
}

func TestChangingTheOfficersWithEveryKeyHere(t *testing.T) {
	r := newRotating(t)
	writer := r.client.Writer(r.one, r.two, r.reviewer, r.joiner)
	if err := writer.RotateOfficers(ctx, r.rotation.Officer, r.rotation.Second, r.rotation.Officers); err != nil {
		t.Fatal(err)
	}
	writer = r.client.Writer(r.one, r.two, r.reviewer)
	err := writer.RotateOfficers(ctx, r.rotation.Officer, r.rotation.Second, r.rotation.Officers)
	if err == nil || !strings.Contains(err.Error(), "no key was given") {
		t.Errorf("without the joiner's key: %v", err)
	}
}

func TestAChangeOfOfficersIsRefused(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(t *testing.T, r *rotating) error
		want string
	}{
		{"one person has not signed", func(t *testing.T, r *rotating) error {
			return r.send(t, r.signedBy(t, r.prepare(t), r.two, r.joiner))
		}, "has not signed"},
		{"run out", func(t *testing.T, r *rotating) error {
			file := r.signedBy(t, r.prepare(t), r.two, r.reviewer, r.joiner)
			file.approvals[1].entry.Credentials.Address.SignatureExpirationLedger = 1
			return r.send(t, file)
		}, "run out"},
		{"sent with another list", func(t *testing.T, r *rotating) error {
			file := r.signedBy(t, r.prepare(t), r.two, r.reviewer, r.joiner)
			r.rotation.Officers = []string{r.two.Address(), r.joiner.Address()}
			return r.send(t, file)
		}, "different call"},
		{"a line removed", func(t *testing.T, r *rotating) error {
			file := r.signedBy(t, r.prepare(t), r.two, r.reviewer, r.joiner)
			file.approvals = file.approvals[:2]
			return r.send(t, file)
		}, "was not given"},
		{"the officers changed meanwhile", func(t *testing.T, r *rotating) error {
			file := r.signedBy(t, r.prepare(t), r.two, r.reviewer, r.joiner)
			// The joiner is an officer already, so the contract no longer asks for them.
			r.server.Approvals = fakerpc.ForRotation(r.reviewer.Address(), r.one.Address(), r.joiner.Address())
			return r.send(t, file)
		}, "did not ask"},
		{"one line names another list", func(t *testing.T, r *rotating) error {
			file := pass(t, r.prepare(t))
			list, _ := file.approvals[2].entry.RootInvocation.Function.ContractFn.Args[2].GetVec()
			(*list)[1] = fakerpc.Address(r.two.Address())
			_, err := r.client.SignRotation(ctx, file, r.two)
			return err
		}, "different calls"},
		{"every line changed after signing", func(t *testing.T, r *rotating) error {
			file := r.signedBy(t, r.prepare(t), r.two, r.reviewer, r.joiner)
			// The same people in another order: the same signers, but not what they signed.
			for i := range file.approvals {
				list, _ := file.approvals[i].entry.RootInvocation.Function.ContractFn.Args[2].GetVec()
				slices.Reverse(*list)
			}
			slices.Reverse(r.rotation.Officers)
			return r.send(t, file)
		}, "Error(Auth"},
		{"someone the change does not ask", func(t *testing.T, r *rotating) error {
			_, err := r.client.SignRotation(ctx, r.prepare(t), r.one)
			return err
		}, "does not ask"},
		{"the same person twice", func(t *testing.T, r *rotating) error {
			file := r.prepare(t)
			file.approvals = append(file.approvals, file.approvals[0])
			_, err := r.client.InspectRotation(file)
			return err
		}, "twice"},
		{"no second officer", func(t *testing.T, r *rotating) error {
			file := r.prepare(t)
			file.approvals = file.approvals[1:]
			_, err := r.client.InspectRotation(file)
			return err
		}, "does not ask the second officer"},
		{"another contract", func(t *testing.T, r *rotating) error {
			file := r.prepare(t)
			other, err := New(r.server.URL, fakerpc.Token)
			if err != nil {
				t.Fatal(err)
			}
			_, err = other.InspectRotation(file)
			return err
		}, "another contract"},
		{"not a file of ours", func(t *testing.T, _ *rotating) error {
			_, err := ParseRotationFile("hello there")
			return err
		}, "not a change of officers"},
		{"an empty file", func(t *testing.T, _ *rotating) error {
			_, err := ParseRotationFile(" \n")
			return err
		}, "not a change of officers"},
		{"the server asks for too few people", func(t *testing.T, r *rotating) error {
			// Everyone who is asked signs truthfully, but the reviewer would be left out.
			r.server.Approvals = func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
				if call.FunctionName != "rotate_officers" {
					return []xdr.SorobanAuthorizationEntry{fakerpc.BySender(call)}
				}
				return []xdr.SorobanAuthorizationEntry{fakerpc.BySender(call), fakerpc.ByAddress(call, *call.Args[1].Address)}
			}
			_, err := r.client.PrepareRotation(ctx, r.rotation)
			return err
		}, "exactly the people"},
		{"one officer as both", func(t *testing.T, r *rotating) error {
			r.rotation.Second = r.rotation.Officer
			_, err := r.client.PrepareRotation(ctx, r.rotation)
			return err
		}, "second, different officer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRotating(t)
			err := tt.run(t, r)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want %q", err, tt.want)
			}
			if len(r.server.Sent) != 0 {
				t.Error("something was sent")
			}
		})
	}
}

func TestAChangeAndAFreezeAreNotMistakenForEachOther(t *testing.T) {
	r := newRotating(t)
	text, err := r.prepare(t).Text()
	if err != nil {
		t.Fatal(err)
	}
	one, err := ParseApproval(strings.Fields(text)[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.Inspect(one); err == nil {
		t.Error("a line of a change of officers passed for a two-officer call")
	}

	_, _, freeze, client, server := twoOfficers(t)
	prepared, err := client.PrepareApproval(ctx, freeze)
	if err != nil {
		t.Fatal(err)
	}
	line, err := prepared.Text()
	if err != nil {
		t.Fatal(err)
	}
	file, err := ParseRotationFile(line)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.InspectRotation(file); err == nil || !strings.Contains(err.Error(), "not a change of officers") {
		t.Errorf("a freeze passed for a change of officers: %v", err)
	}
	if len(server.Sent) != 0 {
		t.Error("something was sent")
	}
}
