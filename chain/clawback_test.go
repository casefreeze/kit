package chain

import (
	"errors"
	"math"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/casefreeze/kit/trustline"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

func TestClawbackSendsTheCaseAndAmountSignedByBoth(t *testing.T) {
	one, two, client, server := writing(t)
	server.Result = fakerpc.Void()
	if err := client.Writer(one, two).Clawback(ctx, one.Address(), two.Address(), 3, 25_5000000); err != nil {
		t.Fatal(err)
	}
	if len(server.Sent) != 1 {
		t.Fatalf("%d sent", len(server.Sent))
	}
	op := server.Sent[0].Operations()[0].Body.MustInvokeHostFunctionOp()
	call := op.HostFunction.MustInvokeContract()
	got, ok := amountOf(call.Args[3])
	if call.FunctionName != "clawback" || uint64(call.Args[2].MustU64()) != 3 || !ok || got != 25_5000000 || len(op.Auth) != 2 {
		t.Errorf("sent %s %v with %d approvals", call.FunctionName, call.Args, len(op.Auth))
	}
}

func TestClawbackNeedsTwoOfficersAndAnAmount(t *testing.T) {
	one, two, client, server := writing(t)
	writer := client.Writer(one, two)
	if err := writer.Clawback(ctx, one.Address(), one.Address(), 3, 1); !errors.Is(err, contract.ErrSecondOfficerNeeded) {
		t.Errorf("one officer twice: %v", err)
	}
	for _, n := range []int64{0, -1} {
		if err := writer.Clawback(ctx, one.Address(), two.Address(), 3, n); !errors.Is(err, contract.ErrBadAmount) {
			t.Errorf("%d: %v", n, err)
		}
	}
	if err := client.Writer(one).Clawback(ctx, one.Address(), two.Address(), 3, 1); err == nil {
		t.Error("sent without the second key")
	}
	if len(server.Sent) != 0 {
		t.Errorf("%d sent", len(server.Sent))
	}
}

func TestClawbackSignedOnTwoComputers(t *testing.T) {
	one, two, client, server := writing(t)
	server.Result = fakerpc.Void()
	call := contract.Clawback{Officer: one.Address(), Second: two.Address(), Case: 3, Amount: 77}
	prepared, err := client.PrepareApproval(ctx, call)
	if err != nil {
		t.Fatal(err)
	}
	asked, err := client.Inspect(roundTrip(t, prepared))
	if err != nil || asked != contract.JointCall(call) {
		t.Fatalf("%+v, %v", asked, err)
	}
	approval, err := client.SignApproval(ctx, prepared, two)
	if err != nil {
		t.Fatal(err)
	}
	// The signature is for this amount and no other.
	writer := client.Writer(one).WithApproval(approval)
	if err := writer.Clawback(ctx, one.Address(), two.Address(), 3, 78); err == nil || len(server.Sent) != 0 {
		t.Errorf("another amount: %v", err)
	}
	if err := writer.Clawback(ctx, one.Address(), two.Address(), 3, 77); err != nil || len(server.Sent) != 1 {
		t.Errorf("%v, %d sent", err, len(server.Sent))
	}
}

// The amount in a request comes from someone else, so it is checked before it is shown or signed.
func TestInspectRefusesABadAmount(t *testing.T) {
	one, two, client, _ := writing(t)
	call := contract.Clawback{Officer: one.Address(), Second: two.Address(), Case: 3, Amount: 77}
	for name, bad := range map[string]xdr.ScVal{
		"nothing":  fakerpc.I128(0, 0),
		"negative": fakerpc.I128(-1, math.MaxUint64),
		"too big":  fakerpc.I128(1, 0),
		"not one":  fakerpc.U64(77),
	} {
		prepared, err := client.PrepareApproval(ctx, call)
		if err != nil {
			t.Fatal(err)
		}
		prepared.entry.RootInvocation.Function.ContractFn.Args[3] = bad
		if _, err := client.Inspect(prepared); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestHolding(t *testing.T) {
	_, _, client, server := writing(t)
	got, err := client.Holding(ctx, fakerpc.Holder)
	if err != nil || got != (trustline.Holding{}) {
		t.Errorf("no trustline: %+v, %v", got, err)
	}
	server.Balances[fakerpc.Holder], server.Offered[fakerpc.Holder] = 100, 40
	for flags, clawback := range map[uint32]bool{0: false, 1: false, 4: true, 5: true} {
		server.Lines[fakerpc.Holder] = flags
		got, err := client.Holding(ctx, fakerpc.Holder)
		want := trustline.Holding{Balance: 100, Offered: 40, Clawback: clawback}
		if err != nil || got != want {
			t.Errorf("flags %d: %+v, %v", flags, got, err)
		}
	}
}

func TestHoldingOfAContract(t *testing.T) {
	client, server := reads(t, nil)
	holder := strkey.MustEncode(strkey.VersionByteContract, make([]byte, 32))
	server.Call = func(_, function string, _ []xdr.ScVal) (xdr.ScVal, string) {
		if function == "balance" {
			return fakerpc.I128(0, 90), ""
		}
		return fakerpc.Struct(fakerpc.Config()), ""
	}
	got, err := client.Holding(ctx, holder)
	if err != nil || got != (trustline.Holding{Balance: 90, Clawback: true}) {
		t.Errorf("%+v, %v", got, err)
	}
}
