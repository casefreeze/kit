package chain

import (
	"errors"
	"testing"

	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/txnbuild"
)

// twoPayments is two payments from two accounts, so both have to sign.
func twoPayments(other string) []txnbuild.Operation {
	pay := func(from string) txnbuild.Operation {
		return &txnbuild.Payment{SourceAccount: from, Destination: fakerpc.Holder, Amount: "1", Asset: txnbuild.NativeAsset{}}
	}
	return []txnbuild.Operation{pay(""), pay(other)}
}

func TestSendSignsForEveryAccountThatPays(t *testing.T) {
	server := fakerpc.New(t)
	payer, other := keypair.MustRandom(), keypair.MustRandom()
	server.Accounts[payer.Address()] = true

	hash, err := NewSender(server.URL).Send(ctx, payer, twoPayments(other.Address()), other)
	if err != nil {
		t.Fatal(err)
	}
	if hash == "" || len(server.Sent) != 1 || len(server.Sent[0].Signatures()) != 2 {
		t.Errorf("hash %q, %d sent", hash, len(server.Sent))
	}
	if _, err := NewSender(server.URL).Send(ctx, payer, twoPayments(other.Address())); err == nil {
		t.Error("sent without the second account's signature")
	}
}

func TestAFailedSendSaysWhichTransaction(t *testing.T) {
	server := fakerpc.New(t)
	payer := keypair.MustRandom()
	server.Accounts[payer.Address()] = true
	server.FinalStatus = "FAILED"

	hash, err := NewSender(server.URL).Send(ctx, payer, twoPayments(""))
	var failed *FailedError
	if !errors.As(err, &failed) || failed.Hash != hash || hash == "" {
		t.Errorf("got %q and %v", hash, err)
	}
}
