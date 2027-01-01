// Pooltrust opens an account's line for shares of the testnet liquidity pool between XLM and a token,
// which the Stellar CLI cannot do, and prints the pool's ID twice: as Horizon writes it (hex) and as
// the CLI takes it (L...). testnet-pool.sh uses it. The account's key is read from HOLDER_KEY.
package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/casefreeze/kit/chain"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/txnbuild"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pooltrust:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return errors.New("usage: pooltrust CODE:ISSUER")
	}
	code, issuer, ok := strings.Cut(os.Args[1], ":")
	if !ok {
		return errors.New("the token is written CODE:ISSUER")
	}
	holder, err := keypair.ParseFull(os.Getenv("HOLDER_KEY"))
	if err != nil {
		return errors.New("HOLDER_KEY is not a secret key")
	}
	xlm, token := txnbuild.NativeAsset{}, txnbuild.CreditAsset{Code: code, Issuer: issuer}
	pool, err := txnbuild.NewLiquidityPoolId(xlm, token)
	if err != nil {
		return err
	}
	line := txnbuild.LiquidityPoolShareChangeTrustAsset{LiquidityPoolParameters: txnbuild.LiquidityPoolParameters{
		AssetA: xlm, AssetB: token, Fee: int32(txnbuild.LiquidityPoolFeeV18),
	}}
	if _, err := chain.NewSender("https://soroban-testnet.stellar.org").Send(context.Background(), holder,
		[]txnbuild.Operation{&txnbuild.ChangeTrust{Line: line, Limit: txnbuild.MaxTrustlineLimit}}); err != nil {
		return err
	}
	id, err := strkey.Encode(strkey.VersionByteLiquidityPool, pool[:])
	if err != nil {
		return err
	}
	fmt.Println(hex.EncodeToString(pool[:]), id)
	return nil
}
