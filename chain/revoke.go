package chain

import (
	"context"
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

// FullRevoke clears both authorization flags on the holder's trustline, which removes their open
// offers. A freeze through the asset contract cannot do this; the issuer's own key has to.
func (c *Client) FullRevoke(ctx context.Context, issuer *keypair.Full, holder string) error {
	code, tokenIssuer, err := c.codeAndIssuer(ctx)
	if err != nil {
		return err
	}
	if issuer.Address() != tokenIssuer {
		return fmt.Errorf("that key is not the issuer of the token (%s)", tokenIssuer)
	}
	_, sequence, err := c.account(ctx, issuer.Address())
	if err != nil {
		return err
	}
	_, err = c.send(ctx, sequence, own(issuer), &txnbuild.SetTrustLineFlags{
		Trustor: holder,
		Asset:   txnbuild.CreditAsset{Code: code, Issuer: tokenIssuer},
		ClearFlags: []txnbuild.TrustLineFlag{
			txnbuild.TrustLineAuthorized,
			txnbuild.TrustLineAuthorizedToMaintainLiabilities,
		},
	})
	return err
}
