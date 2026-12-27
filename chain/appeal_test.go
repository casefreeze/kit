package chain

import (
	"strings"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// appealing returns a holder with an open case, and a server on which they exist.
func appealing(t *testing.T) (holder *keypair.Full, client *Client, server *fakerpc.Server) {
	holder = keypair.MustRandom()
	client, server = reads(t, map[string]xdr.ScVal{
		"case":   fakerpc.Struct(fakerpc.Case(holder.Address())),
		"appeal": fakerpc.Void(),
	})
	server.Accounts[holder.Address()] = true
	return holder, client, server
}

func TestAppealIsSignedAndSentByTheHolder(t *testing.T) {
	holder, client, server := appealing(t)
	if err := client.Writer(holder).Appeal(ctx, 1, contract.Fingerprint{9}); err != nil {
		t.Fatal(err)
	}
	if len(server.Sent) != 1 {
		t.Fatalf("%d transactions sent", len(server.Sent))
	}
	from := server.Sent[0].SourceAccount().ToAccountId().Address()
	call := server.Sent[0].Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
	if from != holder.Address() || call.FunctionName != "appeal" || uint64(call.Args[0].MustU64()) != 1 ||
		call.Args[1].MustBytes()[0] != 9 {
		t.Errorf("sent %s from %s", call.FunctionName, from)
	}
}

func TestOnlyTheHolderCanAppeal(t *testing.T) {
	_, client, server := appealing(t)
	err := client.Writer(keypair.MustRandom()).Appeal(ctx, 1, contract.Fingerprint{9})
	if err == nil || !strings.Contains(err.Error(), "only the holder") {
		t.Errorf("got %v", err)
	}
	if len(server.Sent) != 0 {
		t.Error("something was sent")
	}
}
