package chain

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

var lateCalls = map[string]func(*Writer, context.Context, string, uint64) error{
	"release_expired":    (*Writer).ReleaseExpired,
	"release_unanswered": (*Writer).ReleaseUnanswered,
}

func TestAnyoneCanSendALateRelease(t *testing.T) {
	for function, release := range lateCalls {
		client, server := reads(t, map[string]xdr.ScVal{function: fakerpc.Void()})
		// The contract asks nobody to approve these.
		server.Approvals = func(xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry { return nil }
		payer := keypair.MustRandom()
		server.Accounts[payer.Address()] = true
		if err := release(client.Writer(payer), ctx, payer.Address(), 4); err != nil {
			t.Fatalf("%s: %v", function, err)
		}
		if len(server.Sent) != 1 {
			t.Fatalf("%s: %d transactions sent", function, len(server.Sent))
		}
		from := server.Sent[0].SourceAccount().ToAccountId().Address()
		call := server.Sent[0].Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
		if from != payer.Address() || string(call.FunctionName) != function || len(call.Args) != 1 || uint64(call.Args[0].MustU64()) != 4 {
			t.Errorf("sent %s from %s", call.FunctionName, from)
		}
	}
}

func TestALateReleaseTheContractRefuses(t *testing.T) {
	client, server := reads(t, nil)
	server.Call = func(string, string, []xdr.ScVal) (xdr.ScVal, string) {
		return xdr.ScVal{}, "HostError: Error(Contract, #23)"
	}
	payer := keypair.MustRandom()
	server.Accounts[payer.Address()] = true
	err := client.Writer(payer).ReleaseUnanswered(ctx, payer.Address(), 4)
	if !errors.Is(err, contract.ErrAnswerNotLate) || len(server.Sent) != 0 {
		t.Errorf("got %v, %d sent", err, len(server.Sent))
	}
	err = client.Writer().ReleaseExpired(ctx, payer.Address(), 4)
	if err == nil || !strings.Contains(err.Error(), "no key was given") {
		t.Errorf("with no key: %v", err)
	}
}
