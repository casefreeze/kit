# Shared setup for the testnet checks: source it, do not run it. It takes the script's two arguments,
# the contract's wasm and the casefreeze binary, and leaves a fresh contract in $RULES, made with the
# Stellar CLI, with three holders (first, second, other) who each have tokens and a standing offer.
# A script that has to wait for a time to run out sets EMERGENCY or ANSWER to fewer seconds first.
# shellcheck source=testnet-common.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-common.sh"

fund issuer one two reviewer stranger first second other
ISSUER=$(addr issuer); ONE=$(addr one); TWO=$(addr two); REVIEWER=$(addr reviewer)
ASSET="FAIR:$ISSUER"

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
  --reviewer "$REVIEWER" --emergency_window "${EMERGENCY:-600}" --cooldown 600 --notice 60 --answer_time "${ANSWER:-600}" 2>/tmp/$RUN-rules.log) && break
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
  unset CASEFREEZE_OFFICER_KEY CASEFREEZE_SECOND_KEY CASEFREEZE_ISSUER_KEY CASEFREEZE_REVIEWER_KEY
  [ "$1" = - ] || export CASEFREEZE_OFFICER_KEY=$(secret "$1")
  [ "$2" = - ] || export CASEFREEZE_SECOND_KEY=$(secret "$2")
  [ "$3" = - ] || export CASEFREEZE_ISSUER_KEY=$(secret "$3")
}
# patiently <arguments>: runs casefreeze, leaving $out and $got. The public server now and then fails to run
# a simulation, before anything is sent, so only that is tried again.
patiently() {
  for try in 1 2 3 4; do
    out=$("$BIN" "$@" 2>&1); got=$?
    echo "$out" | grep -qF "asking the RPC server: [-32004]" || return 0
    sleep 8
  done
}
# expect <exit code> <text it must say> <command...>
expect() {
  local code=$1 want=$2; shift 2
  patiently "$@" --contract "$RULES"
  echo "$out" | sed 's/^/    /'
  [ "$got" = "$code" ] || die "exit $got, want $code: $*"
  echo "$out" | grep -qF "$want" || die "output lacks '$want': $*"
}
count() { [ "$(read_ case_count)" = "$1" ] || die "case count is $(read_ case_count), want $1"; echo "ok      cases: $1"; }
