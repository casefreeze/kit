/**
 * What a holder's trustline says.
 * "limited" is a freeze through the asset contract: no sending, but old offers stay open.
 * "revoked" is a full revoke: offers are gone.
 */
export type TrustlineState = "authorized" | "limited" | "revoked";
