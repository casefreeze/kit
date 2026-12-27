package chain

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// twoOfficers returns a freeze for officers who each hold their own key.
func twoOfficers(t *testing.T) (one, two *keypair.Full, freeze contract.OrderedFreeze, client *Client, server *fakerpc.Server) {
	one, two, client, server = writing(t)
	freeze = contract.OrderedFreeze{
		Officer: one.Address(), Second: two.Address(), Holder: fakerpc.Holder,
		Reason: reason, Order: order, Court: true,
	}
	return
}

func signed(t *testing.T, client *Client, freeze contract.OrderedFreeze, two *keypair.Full) Approval {
	prepared, err := client.PrepareApproval(ctx, freeze)
	if err != nil {
		t.Fatal(err)
	}
	approval, err := client.SignApproval(ctx, prepared, two)
	if err != nil {
		t.Fatal(err)
	}
	return approval
}

// roundTrip is what happens to an approval between two computers.
func roundTrip(t *testing.T, a Approval) Approval {
	text, err := a.Text()
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseApproval(text + "\n")
	if err != nil {
		t.Fatal(err)
	}
	return back
}

// waiting is who has still to sign.
func waiting(t *testing.T, a Approval) []string {
	t.Helper()
	people, err := a.Waiting()
	if err != nil {
		t.Fatal(err)
	}
	return people
}

// only is an approval with one entry.
func only(entry xdr.SorobanAuthorizationEntry) Approval {
	return Approval{[]xdr.SorobanAuthorizationEntry{entry}}
}

func send(client *Client, one *keypair.Full, a Approval, f contract.OrderedFreeze) (uint64, error) {
	return client.Writer(one).WithApproval(a).
		FreezeWithOrder(ctx, f.Officer, f.Second, f.Holder, f.Reason, f.Order, f.Court)
}

func TestTwoOfficersOnTwoComputers(t *testing.T) {
	for _, newer := range []bool{false, true} {
		one, two, freeze, client, server := twoOfficers(t)
		if newer {
			server.Approvals = func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
				second := fakerpc.ByAddress(call, *call.Args[1].Address)
				second.Credentials = xdr.SorobanCredentials{
					Type:      xdr.SorobanCredentialsTypeSorobanCredentialsAddressV2,
					AddressV2: second.Credentials.Address,
				}
				return []xdr.SorobanAuthorizationEntry{fakerpc.BySender(call), second}
			}
		}
		prepared, err := client.PrepareApproval(ctx, freeze)
		if err != nil {
			t.Fatal(err)
		}
		if got := waiting(t, prepared); !slices.Equal(got, []string{two.Address()}) {
			t.Fatalf("a prepared approval waits for %v", got)
		}
		asked, err := client.Inspect(ctx, roundTrip(t, prepared))
		if err != nil || asked != freeze {
			t.Fatalf("got %+v, %v", asked, err)
		}
		approval, err := client.SignApproval(ctx, prepared, two)
		if err != nil {
			t.Fatal(err)
		}
		if len(waiting(t, approval)) != 0 || len(waiting(t, prepared)) != 1 {
			t.Error("signing should return a signed copy and leave the original")
		}
		// The first officer's computer has no key for the second.
		if _, err := send(client, one, roundTrip(t, approval), freeze); err != nil {
			t.Fatalf("newer %v: %v", newer, err)
		}
		if len(server.Sent) != 1 {
			t.Fatalf("newer %v: %d sent", newer, len(server.Sent))
		}
	}
}

func TestOnlyTheAskedOfficerCanSign(t *testing.T) {
	one, _, freeze, client, _ := twoOfficers(t)
	prepared, err := client.PrepareApproval(ctx, freeze)
	if err != nil {
		t.Fatal(err)
	}
	for name, key := range map[string]*keypair.Full{"the first officer": one, "a stranger": keypair.MustRandom()} {
		if _, err := client.SignApproval(ctx, prepared, key); err == nil {
			t.Errorf("%s signed as the second officer", name)
		}
	}
}

func TestInspectRefusesWhatIsNotThisFreeze(t *testing.T) {
	_, two, freeze, client, _ := twoOfficers(t)
	_, args, err := jointArgs(freeze)
	if err != nil {
		t.Fatal(err)
	}
	good, err := client.rulesCall("freeze_with_order", args...)
	if err != nil {
		t.Fatal(err)
	}
	second := *fakerpc.Address(two.Address()).Address
	change := func(f func(*xdr.InvokeContractArgs)) Approval {
		call := good
		call.Args = append(xdr.ScVec{}, good.Args...)
		f(&call)
		return only(fakerpc.ByAddress(call, second))
	}
	under := fakerpc.ByAddress(good, second)
	under.RootInvocation.SubInvocations = []xdr.SorobanAuthorizedInvocation{under.RootInvocation}

	for _, tt := range []struct {
		name string
		a    Approval
		want string
	}{
		{"another contract", change(func(c *xdr.InvokeContractArgs) {
			c.ContractAddress = *fakerpc.Address(fakerpc.Token).Address
		}), "another contract"},
		{"another call", change(func(c *xdr.InvokeContractArgs) { c.FunctionName = "refreeze" }), "not a call two officers approve"},
		{"too few arguments", change(func(c *xdr.InvokeContractArgs) { c.Args = c.Args[:5] }), "not a call two officers approve"},
		{"something underneath", only(under), "more than one call"},
		{"asked of someone else", only(fakerpc.ByAddress(good, *fakerpc.Address(fakerpc.Reviewer).Address)), "second officer"},
		{"asked of someone else too", Approval{[]xdr.SorobanAuthorizationEntry{fakerpc.ByAddress(good, second),
			fakerpc.ByAddress(good, *fakerpc.Address(fakerpc.Reviewer).Address)}}, "exactly the people"},
		{"nothing in it", Approval{}, "not an approval"},
		{"no fingerprint", change(func(c *xdr.InvokeContractArgs) { c.Args[3] = fakerpc.Void() }), "fingerprint"},
		{"no court mark", change(func(c *xdr.InvokeContractArgs) { c.Args[5] = fakerpc.Void() }), "court mark"},
		{"no holder", change(func(c *xdr.InvokeContractArgs) { c.Args[2] = fakerpc.Void() }), "malformed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := client.Inspect(ctx, tt.a); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if _, err := client.SignApproval(ctx, tt.a, two); err == nil {
				t.Error("it was signed")
			}
		})
	}
}

func TestParseApprovalRefusesOtherText(t *testing.T) {
	sender, err := xdr.MarshalBase64(fakerpc.BySender(xdr.InvokeContractArgs{
		ContractAddress: *fakerpc.Address(fakerpc.Rules).Address,
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"", "hello", "AAAA", sender} {
		if _, err := ParseApproval(text); err == nil {
			t.Errorf("%q was accepted", text)
		}
	}
}

func TestPrepareAsksTheContractFirst(t *testing.T) {
	_, _, freeze, client, server := twoOfficers(t)
	server.Call = func(_, _ string, _ []xdr.ScVal) (xdr.ScVal, string) {
		return xdr.ScVal{}, "HostError: Error(Contract, #2)"
	}
	if _, err := client.PrepareApproval(ctx, freeze); !errors.Is(err, contract.ErrNotAnOfficer) {
		t.Errorf("got %v", err)
	}
	freeze.Second = freeze.Officer
	if _, err := client.PrepareApproval(ctx, freeze); !errors.Is(err, contract.ErrSecondOfficerNeeded) {
		t.Errorf("one officer twice: got %v", err)
	}
}

// A dishonest server must not get the second officer to sign a different freeze.
func TestPrepareRefusesAnotherFreezeFromTheServer(t *testing.T) {
	_, _, freeze, client, server := twoOfficers(t)
	server.Approvals = func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
		other := call
		other.Args = append(xdr.ScVec{}, call.Args...)
		other.Args[2] = fakerpc.Address(fakerpc.Reviewer)
		return []xdr.SorobanAuthorizationEntry{fakerpc.ByAddress(other, *call.Args[1].Address)}
	}
	if _, err := client.PrepareApproval(ctx, freeze); !errors.Is(err, ErrRefusedToSign) {
		t.Errorf("got %v", err)
	}
}

func TestAnApprovalOnlyWorksForItsOwnFreeze(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(t *testing.T, one, two *keypair.Full, f contract.OrderedFreeze, client *Client, server *fakerpc.Server) error
		want string
	}{
		{"not signed", func(t *testing.T, one, _ *keypair.Full, f contract.OrderedFreeze, client *Client, _ *fakerpc.Server) error {
			prepared, err := client.PrepareApproval(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			_, err = send(client, one, prepared, f)
			return err
		}, "not signed"},
		{"run out", func(t *testing.T, one, two *keypair.Full, f contract.OrderedFreeze, client *Client, _ *fakerpc.Server) error {
			a := signed(t, client, f, two)
			a.entries[0].Credentials.Address.SignatureExpirationLedger = 1
			_, err := send(client, one, a, f)
			return err
		}, "run out"},
		{"another holder", func(t *testing.T, one, two *keypair.Full, f contract.OrderedFreeze, client *Client, _ *fakerpc.Server) error {
			a := signed(t, client, f, two)
			f.Holder = fakerpc.Reviewer
			_, err := send(client, one, a, f)
			return err
		}, "different call"},
		{"changed after signing", func(t *testing.T, one, two *keypair.Full, f contract.OrderedFreeze, client *Client, _ *fakerpc.Server) error {
			a := signed(t, client, f, two)
			// The file is edited to name another holder, and sent as edited.
			a.entries[0].RootInvocation.Function.ContractFn.Args[2] = fakerpc.Address(fakerpc.Reviewer)
			f.Holder = fakerpc.Reviewer
			_, err := send(client, one, a, f)
			return err
		}, "Error(Auth"},
		{"the contract asks someone else", func(t *testing.T, one, two *keypair.Full, f contract.OrderedFreeze, client *Client, server *fakerpc.Server) error {
			a := signed(t, client, f, two)
			server.Approvals = func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
				return []xdr.SorobanAuthorizationEntry{fakerpc.ByAddress(call, *fakerpc.Address(fakerpc.Reviewer).Address)}
			}
			_, err := send(client, one, a, f)
			return err
		}, "was not given"},
		{"the contract asks nobody", func(t *testing.T, one, two *keypair.Full, f contract.OrderedFreeze, client *Client, server *fakerpc.Server) error {
			a := signed(t, client, f, two)
			server.Approvals = func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
				return []xdr.SorobanAuthorizationEntry{fakerpc.BySender(call)}
			}
			_, err := send(client, one, a, f)
			return err
		}, "did not ask"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			one, two, freeze, client, server := twoOfficers(t)
			err := tt.run(t, one, two, freeze, client, server)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if len(server.Sent) != 0 {
				t.Error("something was sent")
			}
		})
	}
}

func TestAUsedApprovalIsSaidPlainly(t *testing.T) {
	one, two, freeze, client, server := twoOfficers(t)
	a := signed(t, client, freeze, two)
	server.Call = func(_, function string, _ []xdr.ScVal) (xdr.ScVal, string) {
		return xdr.ScVal{}, "HostError: Error(Auth, ExistingValue)\n\nEvent log: ..."
	}
	if _, err := send(client, one, a, freeze); !errors.Is(err, ErrApprovalUsed) {
		t.Errorf("got %v", err)
	}
}

func TestReleaseSignedOnTwoComputers(t *testing.T) {
	one, two, _, client, server := twoOfficers(t)
	release := contract.Release{Officer: one.Address(), Second: two.Address(), Case: 3}
	prepared, err := client.PrepareApproval(ctx, release)
	if err != nil {
		t.Fatal(err)
	}
	asked, err := client.Inspect(ctx, roundTrip(t, prepared))
	if err != nil || asked != contract.JointCall(release) {
		t.Fatalf("got %+v, %v", asked, err)
	}
	approval, err := client.SignApproval(ctx, prepared, two)
	if err != nil {
		t.Fatal(err)
	}
	writer := client.Writer(one).WithApproval(roundTrip(t, approval))
	// The approval of case 3 cannot release case 4.
	if err := writer.Release(ctx, one.Address(), two.Address(), 4); err == nil || len(server.Sent) != 0 {
		t.Fatalf("another case: %v, %d sent", err, len(server.Sent))
	}
	server.Result = fakerpc.Void()
	if err := writer.Release(ctx, one.Address(), two.Address(), 3); err != nil || len(server.Sent) != 1 {
		t.Fatalf("%v, %d sent", err, len(server.Sent))
	}
}

func TestInspectRefusesAReleaseWithNoCaseNumber(t *testing.T) {
	_, two, _, client, _ := twoOfficers(t)
	call, err := client.rulesCall("release", fakerpc.Address(fakerpc.Officer), fakerpc.Address(two.Address()), fakerpc.Void())
	if err != nil {
		t.Fatal(err)
	}
	a := only(fakerpc.ByAddress(call, *fakerpc.Address(two.Address()).Address))
	if _, err := client.Inspect(ctx, a); err == nil || !strings.Contains(err.Error(), "case number") {
		t.Errorf("got %v", err)
	}
}
