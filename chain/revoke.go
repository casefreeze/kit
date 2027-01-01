package chain

import (
	"context"
	"errors"
	"fmt"

	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/txnbuild"
)

// Issuer is the account that issued the token.
func (c *Client) Issuer(ctx context.Context) (string, error) {
	_, issuer, err := c.codeAndIssuer(ctx)
	return issuer, err
}

// TokenName is the token as CODE:ISSUER.
func (c *Client) TokenName(ctx context.Context) (string, error) {
	code, issuer, err := c.codeAndIssuer(ctx)
	if err != nil {
		return "", err
	}
	return code + ":" + issuer, nil
}

func (c *Client) codeAndIssuer(ctx context.Context) (code, issuer string, err error) {
	asset, err := c.tokenAsset(ctx)
	if err != nil {
		return "", "", err
	}
	var kind string
	err = asset.Extract(&kind, &code, &issuer)
	return code, issuer, err
}

// pin is the smallest amount of a token, which is all it takes to stop a trustline being deleted.
const pin = "0.0000001"

// FullRevoke clears both authorization flags on the holder's trustline, which removes their open
// offers. A freeze through the asset contract cannot do this; the issuer's own key has to.
//
// A holder may delete an empty trustline, and the freeze goes with it. So when the line is empty, the
// same transaction also pays the smallest amount of the token onto it: revoke, which removes the
// offers, then allow, pay and revoke again. The offers go first, because one that fills the line
// would otherwise keep the payment out.
func (c *Client) FullRevoke(ctx context.Context, issuer *keypair.Full, holder string) error {
	code, tokenIssuer, err := c.codeAndIssuer(ctx)
	if err != nil {
		return err
	}
	if issuer.Address() != tokenIssuer {
		return fmt.Errorf("that key is not the issuer of the token (%s)", tokenIssuer)
	}
	line, err := c.line(ctx, holder)
	if err != nil {
		return err
	}
	asset := txnbuild.CreditAsset{Code: code, Issuer: tokenIssuer}
	revoke := &txnbuild.SetTrustLineFlags{
		Trustor: holder,
		Asset:   asset,
		ClearFlags: []txnbuild.TrustLineFlag{
			txnbuild.TrustLineAuthorized,
			txnbuild.TrustLineAuthorizedToMaintainLiabilities,
		},
	}
	send := func(ops ...txnbuild.Operation) error {
		_, sequence, err := c.account(ctx, issuer.Address())
		if err != nil {
			return err
		}
		_, _, err = c.sendAll(ctx, sequence, own(issuer), ops)
		return err
	}
	if line != nil && line.Balance == 0 {
		err := send(revoke,
			&txnbuild.SetTrustLineFlags{Trustor: holder, Asset: asset, SetFlags: []txnbuild.TrustLineFlag{txnbuild.TrustLineAuthorized}},
			&txnbuild.Payment{Destination: holder, Asset: asset, Amount: pin},
			revoke)
		// When it is unknown whether that went through, nothing more is sent. Otherwise the revoke
		// still has to happen: an issuer key too light to make a payment can revoke all the same.
		if err == nil || errors.Is(err, ErrUnconfirmed) {
			return err
		}
	}
	return send(revoke)
}
