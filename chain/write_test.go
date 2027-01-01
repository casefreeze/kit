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

var (
	reason = contract.Fingerprint{1}
	order  = contract.Fingerprint{2}
)

// writing returns two officers, a client, and a server on which they exist.
func writing(t *testing.T) (one, two *keypair.Full, client *Client, server *fakerpc.Server) {
	client, server = reads(t, map[string]xdr.ScVal{
		"freeze":            fakerpc.U64(1),
		"freeze_with_order": fakerpc.U64(1),
		"release":           fakerpc.Void(),
		"config":            fakerpc.Struct(fakerpc.Config()),
		"name":              fakerpc.Text("FAIR:" + fakerpc.Issuer),
	})
	one, two = keypair.MustRandom(), keypair.MustRandom()
	server.Accounts[one.Address()] = true
	return one, two, client, server
}

func TestFreezeSendsWhatItWasAsked(t *testing.T) {
	one, _, client, server := writing(t)
	// Another case was opened between the simulation and the transaction.
	server.Result = fakerpc.U64(5)
	id, err := client.Writer(one).Freeze(ctx, one.Address(), fakerpc.Holder, reason)
	if err != nil {
		t.Fatal(err)
	}
	if id != 5 {
		t.Errorf("case %d, want the one the finished transaction returned", id)
	}
	if len(server.Sent) != 1 {
		t.Fatalf("%d transactions sent", len(server.Sent))
	}
	call := server.Sent[0].Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
	holder, err := addressString(call.Args[1])
	if err != nil {
		t.Fatal(err)
	}
	if call.FunctionName != "freeze" || holder != fakerpc.Holder || byte(call.Args[2].MustBytes()[0]) != 1 {
		t.Errorf("sent %s for %s", call.FunctionName, holder)
	}
}

// The server checks the second officer's signature the way the network does, for both kinds.
func TestFreezeWithOrderIsSignedByBothOfficers(t *testing.T) {
	for _, newer := range []bool{false, true} {
		one, two, client, server := writing(t)
		server.Approvals = func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
			second := fakerpc.ByAddress(call, *call.Args[1].Address)
			if newer {
				second.Credentials = xdr.SorobanCredentials{
					Type:      xdr.SorobanCredentialsTypeSorobanCredentialsAddressV2,
					AddressV2: second.Credentials.Address,
				}
			}
			return []xdr.SorobanAuthorizationEntry{fakerpc.BySender(call), second}
		}
		if _, err := client.Writer(one, two).FreezeWithOrder(ctx, one.Address(), two.Address(), fakerpc.Holder, reason, order, true); err != nil {
			t.Fatalf("newer %v: %v", newer, err)
		}
		if len(server.Sent) != 1 {
			t.Fatalf("newer %v: %d transactions sent", newer, len(server.Sent))
		}
	}
}

func TestItRefusesToSignAnythingElse(t *testing.T) {
	one, two, stranger := keypair.MustRandom(), keypair.MustRandom(), keypair.MustRandom()
	address := func(key *keypair.Full) xdr.ScAddress { return *fakerpc.Address(key.Address()).Address }
	type approvals = []xdr.SorobanAuthorizationEntry

	for _, tt := range []struct {
		name string
		ask  func(call xdr.InvokeContractArgs) approvals
	}{
		{"a different call", func(call xdr.InvokeContractArgs) approvals {
			other := call
			other.FunctionName = "hand_back"
			return approvals{fakerpc.BySender(call), fakerpc.ByAddress(other, address(two))}
		}},
		{"something underneath the call", func(call xdr.InvokeContractArgs) approvals {
			entry := fakerpc.ByAddress(call, address(two))
			entry.RootInvocation.SubInvocations = []xdr.SorobanAuthorizedInvocation{entry.RootInvocation}
			return approvals{fakerpc.BySender(call), entry}
		}},
		{"a signer we have no key for", func(call xdr.InvokeContractArgs) approvals {
			return approvals{fakerpc.ByAddress(call, address(two)), fakerpc.ByAddress(call, address(stranger))}
		}},
		{"the same signer twice", func(call xdr.InvokeContractArgs) approvals {
			return approvals{fakerpc.ByAddress(call, address(two)), fakerpc.ByAddress(call, address(two))}
		}},
		{"no approval from the second officer", func(call xdr.InvokeContractArgs) approvals {
			return approvals{fakerpc.BySender(call)}
		}},
		{"an unknown kind of approval", func(call xdr.InvokeContractArgs) approvals {
			entry := fakerpc.ByAddress(call, address(two))
			entry.Credentials = xdr.SorobanCredentials{
				Type: xdr.SorobanCredentialsTypeSorobanCredentialsAddressWithDelegates,
				AddressWithDelegates: &xdr.SorobanAddressCredentialsWithDelegates{
					AddressCredentials: *entry.Credentials.Address,
				},
			}
			return approvals{fakerpc.BySender(call), entry}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, _, client, server := writing(t)
			server.Accounts[one.Address()] = true
			server.Approvals = tt.ask
			_, err := client.Writer(one, two).FreezeWithOrder(ctx, one.Address(), two.Address(), fakerpc.Holder, reason, order, false)
			if !errors.Is(err, ErrRefusedToSign) {
				t.Errorf("got %v, want a refusal to sign", err)
			}
			if len(server.Sent) != 0 {
				t.Error("something was sent")
			}
		})
	}
}

func TestNothingIsSentWhenItShouldNotBe(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(one *keypair.Full, server *fakerpc.Server)
		want   string
	}{
		{"a fee over the limit", func(_ *keypair.Full, s *fakerpc.Server) { s.Fee = maxResourceFee + 1 }, "more than the limit"},
		{"an account that does not exist", func(one *keypair.Full, s *fakerpc.Server) { delete(s.Accounts, one.Address()) }, "is it funded?"},
		{"a refusal by the contract", func(_ *keypair.Full, s *fakerpc.Server) {
			s.Call = func(_, _ string, _ []xdr.ScVal) (xdr.ScVal, string) {
				return xdr.ScVal{}, "HostError: Error(Contract, #2)"
			}
		}, "not an officer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			one, _, client, server := writing(t)
			tt.change(one, server)
			_, err := client.Writer(one).Freeze(ctx, one.Address(), fakerpc.Holder, reason)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if len(server.Sent) != 0 {
				t.Error("something was sent")
			}
		})
	}
}

func TestAKeyIsNeededForEverySigner(t *testing.T) {
	one, two, client, server := writing(t)
	if _, err := client.Writer().Freeze(ctx, one.Address(), fakerpc.Holder, reason); err == nil {
		t.Error("froze without the officer's key")
	}
	_, err := client.Writer(one).FreezeWithOrder(ctx, one.Address(), two.Address(), fakerpc.Holder, reason, order, false)
	if err == nil || !strings.Contains(err.Error(), "no key") {
		t.Errorf("got %v", err)
	}
	_, err = client.Writer(one).FreezeWithOrder(ctx, one.Address(), one.Address(), fakerpc.Holder, reason, order, false)
	if !errors.Is(err, contract.ErrSecondOfficerNeeded) {
		t.Errorf("one officer twice: got %v", err)
	}
	if len(server.Sent) != 0 {
		t.Error("something was sent")
	}
}

func TestASentTransactionIsReportedTruthfully(t *testing.T) {
	for _, tt := range []struct {
		name        string
		send, final string
		unconfirmed bool
		want        string
	}{
		{"not taken", "TRY_AGAIN_LATER", "SUCCESS", false, "nothing was changed"},
		{"failed on chain", "PENDING", "FAILED", false, "nothing was changed"},
		{"lost track", "PENDING", "", true, "check with watch"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			one, _, client, server := writing(t)
			server.SendStatus, server.FinalStatus = tt.send, tt.final
			_, err := client.Writer(one).Freeze(ctx, one.Address(), fakerpc.Holder, reason)
			if err == nil || !strings.Contains(err.Error(), tt.want) || errors.Is(err, ErrUnconfirmed) != tt.unconfirmed {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestFullRevokeClearsBothFlags(t *testing.T) {
	issuer := keypair.MustRandom()
	_, _, client, server := writing(t)
	server.Call = func(_, function string, _ []xdr.ScVal) (xdr.ScVal, string) {
		if function == "name" {
			return fakerpc.Text("FAIR:" + issuer.Address()), ""
		}
		return fakerpc.Struct(fakerpc.Config()), ""
	}
	server.Accounts[issuer.Address()] = true

	// The stranger's account exists, so only the issuer check can stop this.
	stranger := keypair.MustRandom()
	server.Accounts[stranger.Address()] = true
	if err := client.FullRevoke(ctx, stranger, fakerpc.Holder); err == nil || len(server.Sent) != 0 {
		t.Errorf("a key that is not the issuer's: %v, %d sent", err, len(server.Sent))
	}
	if err := client.FullRevoke(ctx, issuer, fakerpc.Holder); err != nil {
		t.Fatal(err)
	}
	op := server.Sent[0].Operations()[0].Body.MustSetTrustLineFlagsOp()
	if op.Trustor.Address() != fakerpc.Holder || op.ClearFlags != 3 || op.SetFlags != 0 {
		t.Errorf("trustor %s, clear %d, set %d", op.Trustor.Address(), op.ClearFlags, op.SetFlags)
	}
}

// An empty line can be deleted, and the freeze with it, so the revoke leaves the smallest amount on it.
func TestFullRevokeOfAnEmptyLineAlsoPaysOntoIt(t *testing.T) {
	issuer := keypair.MustRandom()
	_, _, client, server := writing(t)
	server.Call = func(_, function string, _ []xdr.ScVal) (xdr.ScVal, string) {
		if function == "name" {
			return fakerpc.Text("FAIR:" + issuer.Address()), ""
		}
		return fakerpc.Struct(fakerpc.Config()), ""
	}
	server.Accounts[issuer.Address()] = true
	server.Lines[fakerpc.Holder] = 2

	if err := client.FullRevoke(ctx, issuer, fakerpc.Holder); err != nil {
		t.Fatal(err)
	}
	ops := server.Sent[0].Operations()
	if len(server.Sent) != 1 || len(ops) != 4 {
		t.Fatalf("%d transactions, %d operations", len(server.Sent), len(ops))
	}
	// Revoke first, which removes the offers, then allow, pay one unit and revoke.
	for i, want := range map[int][2]xdr.Uint32{0: {3, 0}, 1: {0, 1}, 3: {3, 0}} {
		flags := ops[i].Body.MustSetTrustLineFlagsOp()
		if flags.ClearFlags != want[0] || flags.SetFlags != want[1] {
			t.Errorf("operation %d: clear %d, set %d", i, flags.ClearFlags, flags.SetFlags)
		}
	}
	payment := ops[2].Body.MustPaymentOp()
	if payment.Destination.Address() != fakerpc.Holder || payment.Amount != 1 {
		t.Errorf("paid %d to %s", payment.Amount, payment.Destination.Address())
	}

	// A line that holds something cannot be deleted, so nothing is paid.
	server.Sent, server.Balances[fakerpc.Holder] = nil, 5
	if err := client.FullRevoke(ctx, issuer, fakerpc.Holder); err != nil || len(server.Sent[0].Operations()) != 1 {
		t.Errorf("a line with a balance: %v, %v", err, server.Sent)
	}

	// If the network will not take the payment, the holder is still revoked.
	server.Sent, server.Balances[fakerpc.Holder] = nil, 0
	server.Refuses = func(ops []xdr.Operation) bool { return len(ops) > 1 }
	if err := client.FullRevoke(ctx, issuer, fakerpc.Holder); err != nil || len(server.Sent) != 1 || len(server.Sent[0].Operations()) != 1 {
		t.Errorf("after a refusal: %v, %d sent", err, len(server.Sent))
	}
}

func TestEveryContractErrorHasItsOwnWords(t *testing.T) {
	seen := map[string]bool{}
	for code := contract.ErrBadSetup; code <= contract.ErrNotTheIssuer; code++ {
		if code >= 15 && code <= 18 {
			continue // the contract no longer has these
		}
		text := code.Error()
		if strings.Contains(text, "unknown reason") || seen[strings.Split(text, " (")[0]] {
			t.Errorf("error %d: %s", code, text)
		}
		seen[strings.Split(text, " (")[0]] = true
	}
	if !strings.Contains(contract.Error(99).Error(), "older than the contract") {
		t.Error("an unknown code should say so")
	}
}

// The asset contract numbers its errors too, and its number 13 is not ours.
func TestTheTokensErrorsAreNotReadAsTheContracts(t *testing.T) {
	client, _ := reads(t, nil)
	message := "HostError: Error(Contract, #13)"
	if err := client.refusal(ctx, fakerpc.Rules, "freeze", message); !errors.Is(err, contract.ErrTooSoon) {
		t.Errorf("from the rules contract: %v", err)
	}
	if err := client.refusal(ctx, fakerpc.Token, "authorized", message); errors.Is(err, contract.ErrTooSoon) {
		t.Errorf("from the token: %v", err)
	}
}

// An archived case is brought back by the same transaction that uses it. The server says which entries
// those are, and the kit has to send that as it is, or the call fails on chain.
func TestWhatHasToBeRestoredIsSent(t *testing.T) {
	one, _, client, server := writing(t)
	archived := []xdr.Uint32{0, 2}
	server.Resources.Ext = xdr.SorobanTransactionDataExt{
		V: 1, ResourceExt: &xdr.SorobanResourcesExtV0{ArchivedSorobanEntries: archived},
	}
	if _, err := client.Writer(one).Freeze(ctx, one.Address(), fakerpc.Holder, reason); err != nil {
		t.Fatal(err)
	}
	sent := server.Sent[0].V1.Tx.Ext.SorobanData
	if sent == nil || sent.Ext.ResourceExt == nil || !slices.Equal(sent.Ext.ResourceExt.ArchivedSorobanEntries, archived) {
		t.Errorf("sent %+v, want the entries the server said to restore", sent)
	}
}
