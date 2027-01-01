#!/usr/bin/env bash
# A holder with an empty line could delete it, and the freeze with it, then add it back and take tokens parked
# elsewhere. Checks on testnet that the kit's freeze leaves the line impossible to delete, even when the holder
# has filled it with an offer to buy. Throwaway keys and test tokens only; the keys are never printed.
#
#   scripts/testnet-empty-line.sh path/to/casefreeze.wasm path/to/casefreeze-binary
# shellcheck source=testnet-lib.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-lib.sh"
HORIZON=https://horizon-testnet.stellar.org

# line <name>: the holder's line as the network has it.
line() {
  sleep 6
  curl -sf -m 30 "$HORIZON/accounts/$(addr "$1")" | python3 -c '
import sys, json
code, issuer = sys.argv[1].split(":")
for b in json.load(sys.stdin)["balances"]:
    if b.get("asset_code") == code and b.get("asset_issuer") == issuer:
        print(b["balance"], "authorized" if b.get("is_authorized") else "not authorized")
        break
else:
    print("no line")' "$ASSET" || die "could not read the account of $1"
}
expect_line() {
  local got
  got=$(line "$1")
  [ "$got" = "$2" ] || die "$1 has: $got, want: $2"
  echo "ok      $1: $got"
}
# refused <reason> <command...>: the network must refuse it, for that reason.
refused() {
  local want=$1 said; shift
  said=$("$@" 2>&1) && die "was allowed: $*"
  echo "$said" | grep -qF "$want" || die "failed for another reason: $(echo "$said" | tail -5)"
  echo "ok      refused ($want)"
}
# parked <name>: puts the holder's 100 tokens in a claimable balance to themself and sets BALANCE to its ID.
parked() {
  tx stellar tx new create-claimable-balance --source "$RUN-$1" --asset "$ASSET" --amount $((100*U)) --claimant "$(addr "$1")"
  sleep 6
  BALANCE=$(curl -sf -m 30 "$HORIZON/claimable_balances?claimant=$(addr "$1")&asset=$ASSET" |
    python3 -c 'import sys,json; print(json.load(sys.stdin)["_embedded"]["records"][0]["id"][8:])') || die "no claimable balance for $1"
}
# escape <name> <balance>: delete the line, add it, claim and pay away, all in one transaction.
escape() {
  stellar tx new change-trust --source "$RUN-$1" --line "$ASSET" --limit 0 --inclusion-fee 1000 --build-only |
    stellar tx op add change-trust --source "$RUN-$1" --line "$ASSET" |
    stellar tx op add claim-claimable-balance --source "$RUN-$1" --balance-id "$2" |
    stellar tx op add payment --source "$RUN-$1" --destination "$(addr stranger)" --asset "$ASSET" --amount $((100*U)) |
    stellar tx sign --sign-with-key "$RUN-$1" | stellar tx send
}

fund empty late
for h in empty late stranger; do
  tx stellar tx new change-trust --source "$RUN-$h" --line "$ASSET"
done
for h in empty late; do
  tx stellar tx new payment --source "$RUN-issuer" --destination "$(addr $h)" --asset "$ASSET" --amount $((100*U))
done
parked empty; EMPTY=$BALANCE
parked late; LATE=$BALANCE
# The worst case for the issuer: a small limit, filled by an offer to buy, at a price nobody here sells at.
tx stellar tx new change-trust --source "$RUN-empty" --line "$ASSET" --limit $U
tx stellar tx new manage-buy-offer --source "$RUN-empty" --selling native --buying "$ASSET" --amount $U --price 1:10
sleep 6
[ "$(offers empty)" = 1 ] || die "the offer to buy was not made"

echo "--- one command, with the issuer's key"
keys one two issuer
expect 0 "the trustline cannot be deleted" freeze --holder "$(addr empty)" --reason reason.txt --order order.txt --court
expect_line empty "0.0000001 not authorized"
[ "$(offers empty)" = 0 ] || die "the offer to buy is still there"
refused InvalidLimit stellar tx new change-trust --source "$RUN-empty" --line "$ASSET" --limit 0
refused InvalidLimit escape empty "$EMPTY"
refused NotAuthorized stellar tx new claim-claimable-balance --source "$RUN-empty" --balance-id "$EMPTY"

echo "--- the issuer's key kept elsewhere, then revoke"
keys one two -
expect 1 "the holder can also delete it" freeze --holder "$(addr late)" --reason reason.txt --order order.txt --court
expect_line late "0.0000000 not authorized"
keys - - issuer
expect 0 "the trustline cannot be deleted" revoke --holder "$(addr late)"
expect_line late "0.0000001 not authorized"
refused InvalidLimit escape late "$LATE"
expect 0 "nothing was sent" revoke --holder "$(addr late)"

echo "--- released, the holder takes back what was parked"
keys one two -
expect 0 "can send again" release --case 1 --holder "$(addr empty)"
tx stellar tx new change-trust --source "$RUN-empty" --line "$ASSET"
tx stellar tx new claim-claimable-balance --source "$RUN-empty" --balance-id "$EMPTY"
expect_line empty "100.0000001 authorized"
echo "DONE"
