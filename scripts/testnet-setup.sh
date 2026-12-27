#!/usr/bin/env bash
# Runs `casefreeze setup` on testnet from nothing, checks what the chain says, and freezes a holder
# with the result. Then finishes a setup that was half done by hand.
#
#   scripts/testnet-setup.sh path/to/casefreeze.wasm path/to/casefreeze-binary
# shellcheck source=testnet-common.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-common.sh"

fund issuer one two reviewer holder
ISSUER=$(addr issuer); ONE=$(addr one); TWO=$(addr two); REVIEWER=$(addr reviewer)
ASSET="FAIR:$ISSUER"

# A few unused bytes at the end give this run code the network has not seen, so uploading it is
# tested too.
cp "$WASM" casefreeze.wasm
{ printf '\000\022\001x'; head -c 16 /dev/urandom; } >>casefreeze.wasm
echo "why they were frozen" >reason.txt
export CASEFREEZE_ISSUER_KEY=$(secret issuer)

settings=(--officers "$ONE,$TWO" --reviewer "$REVIEWER" --wasm casefreeze.wasm
  --emergency-window 10m --cooldown 10m --notice 1m --answer-time 10m)
# run <exit code> <text it must say> <casefreeze arguments...>
run() {
  local code=$1 want=$2; shift 2
  out=$("$BIN" "$@" 2>&1); got=$?
  out=${out//$'\r'/}
  echo "$out" | sed 's/^/    /'
  [ "$got" = "$code" ] || die "exit $got, want $code: $1"
  echo "$out" | grep -qF -- "$want" || die "output lacks '$want': $1"
}
# account <name> <python expression over the account as a>. Horizon is used only to report.
account() {
  for try in 1 2 3 4 5; do
    curl -sf -m 30 "https://horizon-testnet.stellar.org/accounts/$(addr "$1")" |
      python3 -c "import sys,json; a=json.load(sys.stdin); print($2)" 2>/dev/null && return 0
    sleep 8
  done
  die "could not read the account of $1"
}
# view <contract> <function>
view() {
  for try in 1 2 3 4 5; do
    stellar contract invoke --id "$1" --source "$RUN-holder" --send=no -- "$2" 2>/dev/null && return 0
    sleep 8
  done
  die "could not read $2"
}
rules_of() { echo "$out" | sed -n 's/.*The rules contract is //p'; }

echo "--- without --yes, nothing is sent"
before=$(account issuer 'a["sequence"]')
run 0 "Nothing was changed" setup --asset FAIR "${settings[@]}"
for step in "1. let the issuer" "2. create the token" "3. upload" "4. create the rules" "5. hand the token over"; do
  echo "$out" | grep -qF "$step" || die "the plan lacks '$step'"
done
[ "$(account issuer 'a["sequence"]')" = "$before" ] || die "something was sent"
echo "ok      nothing sent"

echo "--- with --yes, the deployment is made"
run 0 "Set up." setup --asset FAIR "${settings[@]}" --yes
RULES=$(rules_of)
[ "$(account issuer 'a["flags"]["auth_revocable"] and a["flags"]["auth_clawback_enabled"]')" = True ] || die "the issuer's flags are not set"
echo "ok      the issuer can freeze and take back"
SAC=$(stellar contract id asset --asset "$ASSET")
[ "$(view "$SAC" admin)" = "\"$RULES\"" ] || die "the token's admin is $(view "$SAC" admin)"
echo "ok      the token is run by $RULES"
config=$(view "$RULES" config)
for part in "$SAC" "$ONE" "$TWO" "$REVIEWER"; do
  echo "$config" | grep -qF "$part" || die "the setup lacks $part: $config"
done
for part in '"emergency_window":"?600"?' '"cooldown":"?600"?' '"notice":"?60"?' '"answer_time":"?600"?'; do
  echo "$config" | grep -qE "$part" || die "the setup lacks $part: $config"
done
echo "ok      the contract says what was asked for"

echo "--- running it again sends nothing"
before=$(account issuer 'a["sequence"]')
run 0 "already in place" setup --asset FAIR "${settings[@]}" --yes
run 2 "already run by" setup --asset FAIR "${settings[@]}" --notice 2m --yes
[ "$(account issuer 'a["sequence"]')" = "$before" ] || die "something was sent"
echo "ok      nothing sent"

echo "--- a holder of the new token can be frozen"
tx stellar tx new change-trust --source "$RUN-holder" --line "$ASSET"
tx stellar tx new payment --source "$RUN-issuer" --destination "$(addr holder)" --asset "$ASSET" --amount 1000000000
export CASEFREEZE_OFFICER_KEY=$(secret one)
run 0 "frozen completely" freeze --contract "$RULES" --holder "$(addr holder)" --reason reason.txt
[ "$(account holder '[b for b in a["balances"] if b.get("asset_code")=="FAIR"][0].get("is_clawback_enabled")')" = True ] ||
  die "tokens could not be taken back from this holder"
echo "ok      the tokens can be taken back"
unset CASEFREEZE_OFFICER_KEY

echo "--- a setup half done by hand is finished, not repeated"
tx stellar contract asset deploy --asset "HALF:$ISSUER" --source "$RUN-issuer"
run 0 "Nothing was changed" setup --asset HALF "${settings[@]}"
for step in "let the issuer" "create the token" "upload"; do
  echo "$out" | grep -qF "$step" && die "it would '$step' again"
done
run 0 "Set up." setup --asset HALF "${settings[@]}" --yes
HALF=$(stellar contract id asset --asset "HALF:$ISSUER")
[ "$(view "$HALF" admin)" = "\"$(rules_of)\"" ] || die "HALF was not handed over"
echo "DONE"
