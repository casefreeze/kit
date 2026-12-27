#!/usr/bin/env bash
# Deploys a rules contract on testnet, puts holders in every state `watch` knows, and records what the
# real network answers. Throwaway keys and test tokens only.
#
#   scripts/testnet-watch.sh path/to/casefreeze.wasm
export PATH=$HOME/.cargo/bin:$HOME/.local/bin:$PATH
export STELLAR_NETWORK=testnet
RPC=https://soroban-testnet.stellar.org
ROOT=$(cd "$(dirname "$0")/.." && pwd)
WASM=$1
[ -f "$WASM" ] || { echo "usage: $0 path/to/casefreeze.wasm" >&2; exit 2; }
die() { echo "STOPPED: $*" >&2; exit 1; }
U=10000000
RUN=cfw$(date +%s)

holders="quiet half bypass appeal lapsed closed gone"
for n in issuer one two reviewer $holders; do
  stellar keys generate "$RUN-$n" --fund >/tmp/$RUN-$n.log 2>&1 &
done
wait
# The faucet now and then drops a request, so make sure each account is really there.
for n in issuer one two reviewer $holders; do
  for try in 1 2 3 4 5; do
    code=$(curl -s -m 30 -o /dev/null -w '%{http_code}' "https://horizon-testnet.stellar.org/accounts/$(stellar keys address "$RUN-$n")")
    [ "$code" = 200 ] && break
    [ "$try" = 5 ] && { echo "STOPPED: could not fund $n" >&2; exit 1; }
    stellar keys fund "$RUN-$n" >/dev/null 2>&1
    sleep 5
  done
done
addr() { stellar keys address "$RUN-$1"; }
ISSUER=$(addr issuer); ONE=$(addr one); TWO=$(addr two); REVIEWER=$(addr reviewer)
ASSET="FAIR:$ISSUER"
tx() { out=$("$@" 2>&1) || { echo "$out" >&2; die "$*"; }; }

tx stellar tx new set-options --source "$RUN-issuer" --set-revocable --set-clawback-enabled
for h in $holders; do tx stellar tx new change-trust --source "$RUN-$h" --line "$ASSET"; done
echo "trustlines made"
SAC=$(stellar contract asset deploy --asset "$ASSET" --source "$RUN-issuer" 2>/tmp/$RUN-sac.log) || die "asset contract"
# A deploy sometimes times out on a slow connection. A second contract left behind does no harm on testnet.
for try in 1 2 3; do
  RULES=$(stellar contract deploy --wasm "$WASM" --source "$RUN-issuer" -- --token "$SAC" --officers "[\"$ONE\",\"$TWO\"]" \
  --reviewer "$REVIEWER" --emergency_window 60 --cooldown 120 --notice 60 --answer_time 3600 2>/tmp/$RUN-rules.log) && break
  [ "$try" = 3 ] && { cat /tmp/$RUN-rules.log >&2; die "rules contract"; }
  sleep 10
done
tx stellar contract invoke --id "$SAC" --source "$RUN-issuer" -- set_admin --new_admin "$RULES"
echo "contract: $RULES"

call() { local who=$1; shift; tx stellar contract invoke --id "$RULES" --source "$RUN-$who" --send=yes -- "$@"; }
h() { printf '%s' "$1" | sha256sum | cut -c1-64; }
ordered() { call one freeze_with_order --officer "$ONE" --second "$RUN-two" --holder "$(addr "$1")" --reason "$(h "$1")" --order "$(h "order $1")" --court false; }
flags() { local who=$1; shift; tx stellar tx new set-trustline-flags --source "$RUN-issuer" --trustor "$(addr "$who")" --asset "$ASSET" "$@"; }
revoke() { flags "$1" --clear-authorize-to-maintain-liabilities; }

ordered quiet; revoke quiet                                                   # case 1: nothing to do
ordered half                                                                  # case 2: second step missing
ordered bypass; flags bypass --set-authorize --clear-authorize-to-maintain-liabilities # case 3: went around
ordered appeal; revoke appeal                                                 # case 4: appeal unanswered
call appeal appeal --case_id 4 --appeal "$(h appeal)"
call one freeze --officer "$ONE" --holder "$(addr lapsed)" --reason "$(h lapsed)"; revoke lapsed # case 5: no order
ordered closed; call one release --officer "$ONE" --second "$RUN-two" --case_id 6             # case 6: closed
ordered gone; tx stellar tx new change-trust --source "$RUN-gone" --line "$ASSET" --limit 0   # case 7: trustline deleted
echo "seven cases made; waiting for the emergency freeze to run out"
sleep 75

# What the real server answers, kept for the unit tests.
DATA=$ROOT/chain/testdata
mkdir -p "$DATA"
record() { # file, contract, call...
  local file=$1 id=$2; shift 2
  envelope=$(stellar contract invoke --id "$id" --source "$RUN-one" --build-only -- "$@" 2>/dev/null) || die "build $file"
  curl -s -m 30 "$RPC" -H 'content-type: application/json' \
    -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"simulateTransaction\",\"params\":{\"transaction\":\"$envelope\"}}" |
    python3 -c 'import sys,json; print(json.load(sys.stdin)["result"]["results"][0]["xdr"])' >"$DATA/$file" || die "record $file"
}
record config.xdr "$RULES" config
record case-appealed.xdr "$RULES" case --case_id 4
record case-emergency.xdr "$RULES" case --case_id 5
record case-closed.xdr "$RULES" case --case_id 6
record name.xdr "$SAC" name
printf 'contract=%s\nasset=%s\ndate=%s\nofficer=%s\nappealed=%s\n' "$RULES" "$ASSET" "$(date -u +%F)" "$ONE" "$(addr appeal)" >"$DATA/recorded.txt"

echo "bypass holder: $(addr bypass)"
echo "expected from watch: cases 7, open 6, attention 2=incomplete 3=bypassed 4=appeal-waiting 5=expired"
echo "run: go run ./cmd/casefreeze watch --contract $RULES"
