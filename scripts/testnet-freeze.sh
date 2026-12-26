#!/usr/bin/env bash
# Runs `casefreeze freeze` and `casefreeze revoke` against a fresh contract on testnet and checks what
# the chain says afterwards. Throwaway keys and test tokens only; the keys are never printed.
#
#   scripts/testnet-freeze.sh path/to/casefreeze.wasm path/to/casefreeze-binary
export PATH=$HOME/.cargo/bin:$HOME/.local/bin:$PATH
export STELLAR_NETWORK=testnet
# Lets a Windows binary run from WSL see the keys.
export WSLENV=CASEFREEZE_OFFICER_KEY:CASEFREEZE_SECOND_KEY:CASEFREEZE_ISSUER_KEY
ROOT=$(cd "$(dirname "$0")/.." && pwd)
WASM=$1
[ -f "$WASM" ] && [ -x "$2" ] || { echo "usage: $0 casefreeze.wasm casefreeze-binary" >&2; exit 2; }
BIN=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
WORK=$(mktemp -d "$ROOT/tmp.XXXXXX")
trap 'rm -rf "$WORK"' EXIT
cd "$WORK" || exit 1
die() { echo "STOPPED: $*" >&2; exit 1; }
U=10000000
RUN=cff$(date +%s)

for n in issuer one two reviewer stranger first second other; do
  stellar keys generate "$RUN-$n" --fund >/tmp/$RUN-$n.log 2>&1 &
done
wait
# The faucet now and then drops a request, so make sure each account is really there.
for n in issuer one two reviewer stranger first second other; do
  for try in 1 2 3 4 5; do
    code=$(curl -s -m 30 -o /dev/null -w '%{http_code}' "https://horizon-testnet.stellar.org/accounts/$(stellar keys address "$RUN-$n")")
    [ "$code" = 200 ] && break
    [ "$try" = 5 ] && { echo "STOPPED: could not fund $n" >&2; exit 1; }
    stellar keys fund "$RUN-$n" >/dev/null 2>&1
    sleep 5
  done
done
addr() { stellar keys address "$RUN-$1"; }
secret() { stellar keys secret "$RUN-$1"; }
ISSUER=$(addr issuer); ONE=$(addr one); TWO=$(addr two); REVIEWER=$(addr reviewer)
ASSET="FAIR:$ISSUER"
# Setup only: retried, because the connection to testnet drops now and then.
tx() {
  for try in 1 2 3 4; do
    out=$("$@" 2>&1) && return 0
    sleep 8
  done
  echo "$out" >&2; die "setup"
}

tx stellar tx new set-options --source "$RUN-issuer" --set-revocable --set-clawback-enabled
for h in first second other; do
  tx stellar tx new change-trust --source "$RUN-$h" --line "$ASSET"
  tx stellar tx new payment --source "$RUN-issuer" --destination "$(addr $h)" --asset "$ASSET" --amount $((100*U))
done
# Standing offers made before any freeze: what a half freeze leaves open.
for h in first second other; do
  tx stellar tx new manage-sell-offer --source "$RUN-$h" --selling "$ASSET" --buying native --amount $((10*U)) --price 1:1
done
tx stellar contract asset deploy --asset "$ASSET" --source "$RUN-issuer"
SAC=$(stellar contract id asset --asset "$ASSET") || die "asset contract"
# A deploy sometimes times out on a slow connection. A second contract left behind does no harm on testnet.
for try in 1 2 3; do
  RULES=$(stellar contract deploy --wasm "$WASM" --source "$RUN-issuer" -- --token "$SAC" --officers "[\"$ONE\",\"$TWO\"]" \
  --reviewer "$REVIEWER" --emergency_window 600 --cooldown 600 --notice 60 2>/tmp/$RUN-rules.log) && break
  [ "$try" = 3 ] && { cat /tmp/$RUN-rules.log >&2; die "rules contract"; }
  sleep 10
done
tx stellar contract invoke --id "$SAC" --source "$RUN-issuer" -- set_admin --new_admin "$RULES"
# offers <name>: how many open offers the account has. Horizon is used only to report.
offers() {
  for try in 1 2 3 4 5; do
    curl -sf -m 30 "https://horizon-testnet.stellar.org/accounts/$(addr "$1")/offers" |
      python3 -c 'import sys,json; print(len(json.load(sys.stdin)["_embedded"]["records"]))' 2>/dev/null && return 0
    sleep 8
  done
  die "could not read the offers of $1"
}
echo "contract: $RULES"
[ "$(offers first)" -ge 1 ] && [ "$(offers second)" -ge 1 ] && [ "$(offers other)" -ge 1 ] || die "the holders have no offers to remove"

echo "why they were frozen" >reason.txt
echo "the order" >order.txt
read_() { stellar contract invoke --id "$RULES" --source "$RUN-other" --send=no -- "$@" 2>/dev/null; }

# keys <officer> <second> <issuer>: names, or - for none.
keys() {
  unset CASEFREEZE_OFFICER_KEY CASEFREEZE_SECOND_KEY CASEFREEZE_ISSUER_KEY
  [ "$1" = - ] || export CASEFREEZE_OFFICER_KEY=$(secret "$1")
  [ "$2" = - ] || export CASEFREEZE_SECOND_KEY=$(secret "$2")
  [ "$3" = - ] || export CASEFREEZE_ISSUER_KEY=$(secret "$3")
}
# expect <exit code> <text it must say> <command...>
expect() {
  local code=$1 want=$2; shift 2
  out=$("$BIN" "$@" --contract "$RULES" 2>&1); got=$?
  echo "$out" | sed 's/^/    /'
  [ "$got" = "$code" ] || die "exit $got, want $code: $*"
  echo "$out" | grep -qF "$want" || die "output lacks '$want': $*"
}
count() { [ "$(read_ case_count)" = "$1" ] || die "case count is $(read_ case_count), want $1"; echo "ok      cases: $1"; }

echo "--- mistakes send nothing"
keys stranger - -
expect 2 "not an officer" freeze --holder "$(addr first)" --reason reason.txt
keys one - stranger
expect 2 "is not the issuer" freeze --holder "$(addr first)" --reason reason.txt
count 0

echo "--- one officer alone, issuer key kept elsewhere"
keys one - -
expect 1 "NOT complete" freeze --holder "$(addr first)" --reason reason.txt
[ "$(offers first)" -ge 1 ] || die "the old offer should still be open"
echo "ok      the old offer is still open"
expect 2 "already has an open case" freeze --holder "$(addr first)" --reason reason.txt
count 1

echo "--- the issuer finishes it"
keys - - other
expect 2 "is not the issuer" revoke --holder "$(addr first)"
keys - - issuer
expect 2 "no open case" revoke --holder "$(addr other)"
expect 0 "frozen completely" revoke --holder "$(addr first)"
sleep 6
[ "$(offers first)" = 0 ] || die "the offer survived the full revoke, or could not be read"
echo "ok      the offer is gone"
expect 0 "nothing was sent" revoke --holder "$(addr first)"

echo "--- two officers and the issuer key in one command"
keys one two issuer
expect 0 "frozen completely" freeze --holder "$(addr second)" --reason reason.txt --order order.txt --court
sleep 6
[ "$(offers second)" = 0 ] || die "the offer survived, or could not be read"
echo "ok      the offer is gone"
count 2
stored=$(read_ case --case_id 2)
for want in "\"reason\":\"$(sha256sum reason.txt | cut -c1-64)\"" "\"order\":\"$(sha256sum order.txt | cut -c1-64)\"" \
  "\"court\":true" "\"opened_by\":\"$ONE\"" "\"holder\":\"$(addr second)\""; do
  echo "$stored" | grep -qF "$want" || { echo "$stored"; die "case 2 lacks $want"; }
done
echo "ok      case 2 holds the two fingerprints, the court mark, the officer and the holder"

echo "--- an ordered freeze by two officers on two computers"
# Each step has only the keys that person would have.
request="--request request.txt"; documents="--reason reason.txt --order order.txt"
keys - - -
expect 0 "Nothing is frozen yet" prepare --officer "$ONE" --second "$TWO" --holder "$(addr other)" $documents --out request.txt
expect 2 "has not signed" submit $request
expect 0 "Nothing was signed" approve $request $documents
echo "something else" >other-order.txt
keys - two -
expect 2 "nothing was signed" approve $request --reason reason.txt --order other-order.txt --sign
expect 0 "Signed" approve $request $documents --sign
count 2
keys two - -
expect 2 "first officer" submit $request
keys one - issuer
expect 0 "frozen completely" submit $request
sleep 6
[ "$(offers other)" = 0 ] || die "the offer survived, or could not be read"
echo "ok      the offer is gone"
count 3
stored=$(read_ case --case_id 3)
for want in "\"order\":\"$(sha256sum order.txt | cut -c1-64)\"" "\"opened_by\":\"$ONE\"" "\"holder\":\"$(addr other)\""; do
  echo "$stored" | grep -qF "$want" || { echo "$stored"; die "case 3 lacks $want"; }
done
echo "ok      case 3 holds the order, the officer and the holder"
# The same approval cannot be used a second time.
expect 2 "already has an open case" submit $request
# Forced past that check, the network itself refuses the signature it has seen.
expect 2 "approval has already been used" submit $request --another
count 3

echo "--- watch sees nothing to do"
keys - - -
expect 0 "open: 3, needing attention: 0" watch
echo "DONE"
