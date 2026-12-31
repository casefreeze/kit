package chain

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// signing stands in for a browser wallet: it signs what it is given with the key it keeps.
func signing(key *keypair.Full) SignElsewhere {
	return func(_ context.Context, unsigned string) (string, error) {
		parsed, err := txnbuild.TransactionFromXDR(unsigned)
		if err != nil {
			return "", err
		}
		tx, ok := parsed.Transaction()
		if !ok || len(tx.Signatures()) != 0 {
			return "", errors.New("not an unsigned transaction")
		}
		if tx, err = tx.Sign(network.TestNetworkPassphrase, key); err != nil {
			return "", err
		}
		return tx.Base64()
	}
}

func TestAHolderAppealsWithTheirWallet(t *testing.T) {
	holder, client, server := appealing(t)
	if err := client.Wallet(holder.Address(), signing(holder)).Appeal(ctx, 1, contract.Fingerprint{9}); err != nil {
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

func TestNothingIsSentUnlessTheWalletSignsWhatItWasAsked(t *testing.T) {
	declined := errors.New("the holder said no")
	for _, tt := range []struct {
		name string
		sign func(holder *keypair.Full) SignElsewhere
		want error
	}{
		{"declined", func(*keypair.Full) SignElsewhere {
			return func(context.Context, string) (string, error) { return "", declined }
		}, declined},
		{"handed back unsigned", func(*keypair.Full) SignElsewhere {
			return func(_ context.Context, unsigned string) (string, error) { return unsigned, nil }
		}, ErrNotAsAsked},
		{"not a transaction", func(*keypair.Full) SignElsewhere {
			return func(context.Context, string) (string, error) { return "junk", nil }
		}, ErrNotAsAsked},
		{"another transaction", func(holder *keypair.Full) SignElsewhere {
			return func(ctx context.Context, _ string) (string, error) {
				other, err := txnbuild.NewTransaction(txnbuild.TransactionParams{
					SourceAccount: &txnbuild.SimpleAccount{AccountID: holder.Address(), Sequence: 1},
					Operations:    []txnbuild.Operation{&txnbuild.BumpSequence{BumpTo: 2}},
					BaseFee:       txnbuild.MinBaseFee,
					Preconditions: txnbuild.Preconditions{TimeBounds: txnbuild.NewInfiniteTimeout()},
				})
				if err != nil {
					return "", err
				}
				unsigned, err := other.Base64()
				if err != nil {
					return "", err
				}
				return signing(holder)(ctx, unsigned)
			}
		}, ErrNotAsAsked},
	} {
		t.Run(tt.name, func(t *testing.T) {
			holder, client, server := appealing(t)
			err := client.Wallet(holder.Address(), tt.sign(holder)).Appeal(ctx, 1, contract.Fingerprint{9})
			if !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
			if len(server.Sent) != 0 {
				t.Error("something was sent")
			}
		})
	}
}

// notAsked fails the test if a wallet is opened.
func notAsked(t *testing.T) SignElsewhere {
	return func(context.Context, string) (string, error) {
		t.Error("the wallet was asked to sign")
		return "", errors.New("asked")
	}
}

func TestOnlyTheHoldersWalletIsOpened(t *testing.T) {
	_, client, server := appealing(t)
	err := client.Wallet(keypair.MustRandom().Address(), notAsked(t)).Appeal(ctx, 1, contract.Fingerprint{9})
	if err == nil || !strings.Contains(err.Error(), "only the holder") {
		t.Errorf("got %v", err)
	}
	if len(server.Sent) != 0 {
		t.Error("something was sent")
	}
}

func TestAWalletIsNeverAskedForMoreThanTheAppeal(t *testing.T) {
	holder, client, server := appealing(t)
	stranger := keypair.MustRandom()
	server.Approvals = func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
		entry := fakerpc.BySender(call)
		entry.RootInvocation.SubInvocations = []xdr.SorobanAuthorizedInvocation{
			fakerpc.ByAddress(call, *fakerpc.Address(stranger.Address()).Address).RootInvocation,
		}
		return []xdr.SorobanAuthorizationEntry{entry}
	}
	err := client.Wallet(holder.Address(), notAsked(t)).Appeal(ctx, 1, contract.Fingerprint{9})
	if !errors.Is(err, ErrRefusedToSign) {
		t.Errorf("got %v, want a refusal", err)
	}
	if len(server.Sent) != 0 {
		t.Error("something was sent")
	}
}

func TestAWalletAcceptsAToken(t *testing.T) {
	holder, client, server := appealing(t)
	issuer := keypair.MustRandom().Address()
	if err := client.Wallet(holder.Address(), signing(holder)).Accept(ctx, "FAIR", issuer); err != nil {
		t.Fatal(err)
	}
	if len(server.Sent) != 1 || len(server.Sent[0].Operations()) != 1 {
		t.Fatalf("%d transactions sent", len(server.Sent))
	}
	change, ok := server.Sent[0].Operations()[0].Body.GetChangeTrustOp()
	asset := change.Line.ToAsset()
	from := server.Sent[0].SourceAccount().ToAccountId().Address()
	if !ok || from != holder.Address() || asset.GetIssuer() != issuer {
		t.Errorf("sent %v from %s", server.Sent[0].Operations()[0].Body.Type, from)
	}
}

func TestAWalletIsNotOpenedForAThingThatIsNotAToken(t *testing.T) {
	holder, client, server := appealing(t)
	if err := client.Wallet(holder.Address(), notAsked(t)).Accept(ctx, "FAIR", "nobody"); err == nil {
		t.Error("accepted")
	}
	if len(server.Sent) != 0 {
		t.Error("something was sent")
	}
}
