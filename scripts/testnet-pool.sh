#!/usr/bin/env bash
# What a freeze does to tokens a holder put in a liquidity pool before it. Runs `casefreeze freeze`,
# `revoke` and `release` on testnet against two holders who are in the pool between XLM and the token,
# and checks what the chain says at each step. It stops if a result differs from what
# casefreeze/contracts docs/LIQUIDITY_POOLS.md says. Throwaway keys and test tokens only; the keys are
# never printed. Needs Go as well.
# Horizon is read only here, to report what happened; the kit does not use it.
#
#   scripts/testnet-pool.sh path/to/casefreeze.wasm path/to/casefreeze-binary
# shellcheck source=testnet-lib.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-lib.sh"

HORIZON=https://horizon-testnet.stellar.org
(cd "$ROOT" && go build -o "$WORK/pooltrust" ./scripts/pooltrust) || die "could not build pooltrust"

deposit() { stellar tx new liquidity-pool-deposit --source "$RUN-$1" --liquidity-pool-id "$POOL_ID" --max-amount-a "$2" --max-amount-b "$3" --min-price 1:2 --max-price 1:2; }
withdraw() { stellar tx new liquidity-pool-withdraw --source "$RUN-$1" --liquidity-pool-id "$POOL_ID" --amount "$2" --min-amount-a 0 --min-amount-b 0; }
# buy <who> <tokens> <most XLM>: buy tokens with XLM, from whoever sells them cheapest.
buy() { stellar tx new path-payment-strict-receive --source "$RUN-$1" --send-asset native --send-max "$3" --destination "$(addr "$1")" --dest-asset "$ASSET" --dest-amount "$2"; }
claim() { stellar tx new claim-claimable-balance --source "$RUN-$1" --balance-id "$2"; }

# ok <what> <command>: must succeed.
ok() {
  local what=$1; shift
  out=$("$@" 2>&1) || { echo "$out" | tail -5 >&2; die "$what"; }
  echo "allowed  $what"
}
# no <reason> <what> <command>: must fail, and for that reason.
no() {
  local want=$1 what=$2; shift 2
  out=$("$@" 2>&1) && die "$what was allowed"
  echo "$out" | grep -qF "$want" || die "$what failed for another reason: $(echo "$out" | tail -5)"
  echo "refused  $what ($want)"
}
# holds <who> <expected>: the account's token line and pool shares, and what waits for it in claimable
# balances. The line printed must contain what is expected.
holds() {
  sleep 6
  state=$(python3 - "$HORIZON" "$(addr "$1")" "$ASSET" "$1" <<'PY'
import json, sys, time, urllib.request

horizon, who, asset, name = sys.argv[1:]
code, issuer = asset.split(":")


def get(url):
    for _ in range(4):
        try:
            return json.load(urllib.request.urlopen(url, timeout=30))
        except OSError:
            time.sleep(5)
    sys.exit("no answer from Horizon")


token, shares = "no line", "0"
for line in get(f"{horizon}/accounts/{who}")["balances"]:
    if line.get("asset_code") == code and line.get("asset_issuer") == issuer:
        send = "yes" if line["is_authorized"] else "no"
        keep = "yes" if line["is_authorized_to_maintain_liabilities"] else "no"
        token = f"{line['balance']} (can send: {send}, may keep offers: {keep})"
    if line["asset_type"] == "liquidity_pool_shares":
        shares = line["balance"]
records = get(f"{horizon}/claimable_balances?claimant={who}&limit=10")["_embedded"]["records"]
waiting = sorted(r["amount"] + (" XLM" if r["asset"] == "native" else " tokens") for r in records)
print(f"state    {name}: tokens {token} | pool shares {shares} | to claim: {', '.join(waiting) or 'nothing'}")
PY
  ) || die "could not read $1"
  echo "$state"
  echo "$state" | grep -qF -- "$2" || die "$1: expected $2"
}
# pool: what the pool holds now.
pool() {
  sleep 6
  curl -sf -m 30 "$HORIZON/liquidity_pools/$POOL" | python3 -c '
import sys, json
r = {("XLM" if x["asset"] == "native" else "tokens"): x["amount"] for x in json.load(sys.stdin)["reserves"]}
print("pool     holds", r["XLM"], "XLM and", r["tokens"], "tokens")' || die "could not read the pool"
}
shares_of() {
  curl -sf -m 30 "$HORIZON/accounts/$(addr "$1")" | python3 -c '
import sys, json
print(next(round(float(b["balance"]) * 10**7) for b in json.load(sys.stdin)["balances"] if b["asset_type"] == "liquidity_pool_shares"))' || die "could not read the shares of $1"
}
# waiting <who> <asset>: the ID of the claimable balance of that asset.
waiting() {
  curl -sf -m 30 "$HORIZON/claimable_balances?claimant=$(addr "$1")&limit=10" | python3 -c '
import sys, json
print(next(r["id"][8:] for r in json.load(sys.stdin)["_embedded"]["records"] if r["asset"] == sys.argv[1]))' "$2" || die "no claimable balance for $1"
}

echo "--- setup: two holders put tokens and XLM in a pool"
# part keeps half of their tokens in their account. whole puts all of theirs in the pool.
fund part whole
for h in part whole; do
  tx stellar tx new change-trust --source "$RUN-$h" --line "$ASSET"
  tx stellar tx new payment --source "$RUN-issuer" --destination "$(addr $h)" --asset "$ASSET" --amount $((100*U))
  ids=$(HOLDER_KEY=$(secret $h) "$WORK/pooltrust" "$ASSET") || die "the pool line of $h"
  read -r POOL POOL_ID <<<"$ids"
done
tx deposit part $((25*U)) $((50*U))
tx deposit whole $((50*U)) $((100*U))
tx stellar tx new change-trust --source "$RUN-stranger" --line "$ASSET"
echo "pool:    $POOL_ID"
holds part "tokens 50.0000000 (can send: yes, may keep offers: yes) | pool shares 35.3553390"
holds whole "tokens 0.0000000 (can send: yes, may keep offers: yes) | pool shares 70.7106780"

echo "--- one officer freezes; the issuer has not done the full revoke"
keys one - -
expect 1 "NOT complete" freeze --holder "$(addr part)" --reason reason.txt
holds part "(can send: no, may keep offers: yes) | pool shares 35.3553390"
no NotAuthorized "part puts more into the pool" deposit part $((1*U)) $((2*U))
pool
# The price in the pool is about half that of the offers, so this can only be filled from the pool.
ok "somebody else buys 10 tokens out of the pool with XLM" buy stranger $((10*U)) $((9*U))
pool
ok "part takes half of their pool shares back" withdraw part $(($(shares_of part) / 2))
holds part "tokens 73.3333333 (can send: no, may keep offers: yes) | pool shares 17.6776695"
pool
no SrcNotAuthorized "part sends one token" stellar tx new payment --source "$RUN-part" --destination "$(addr stranger)" --asset "$ASSET" --amount $((1*U))

echo "--- the issuer finishes the freeze"
keys - - issuer
expect 0 "frozen completely" revoke --holder "$(addr part)"
holds part "may keep offers: no) | pool shares 0 | to claim: 13.3955438 XLM, 23.3333333 tokens"
pool

echo "--- a complete freeze on a holder whose tokens are all in the pool"
keys one two issuer
expect 0 "frozen completely" freeze --holder "$(addr whole)" --reason reason.txt --order order.txt
holds whole "tokens 0.0000001 (can send: no, may keep offers: no) | pool shares 0 | to claim: 53.5821752 XLM, 93.3333334 tokens"
# Both holders are out, and a pool that nobody has a share of is gone.
sleep 6
[ "$(curl -s -m 30 -o /dev/null -w '%{http_code}' "$HORIZON/liquidity_pools/$POOL")" = 404 ] || die "the pool is still there"
echo "pool     gone: nobody has a share of it any more"
XLM_BACK=$(waiting whole native) || exit 1
TOKENS_BACK=$(waiting whole "$ASSET") || exit 1
ok "whole claims the XLM" claim whole "$XLM_BACK"
no NotAuthorized "whole claims the tokens" claim whole "$TOKENS_BACK"
no InvalidLimit "whole deletes the trustline" stellar tx new change-trust --source "$RUN-whole" --line "$ASSET" --limit 0
holds whole "tokens 0.0000001 (can send: no, may keep offers: no) | pool shares 0 | to claim: 93.3333334 tokens"

echo "--- the case ends"
keys one two -
expect 0 "can send again" release --case 2 --holder "$(addr whole)"
ok "whole claims the tokens" claim whole "$TOKENS_BACK"
holds whole "tokens 93.3333335 (can send: yes, may keep offers: yes) | pool shares 0 | to claim: nothing"
count 2
echo "DONE"
