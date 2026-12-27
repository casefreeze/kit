#!/usr/bin/env bash
# A reviewer whose first key is lost carries on with a spare one on the same account, on testnet,
# with `casefreeze`. Also checks what setup says about the reviewer's keys. Throwaway keys and test
# tokens only; the keys are never printed.
#
#   scripts/testnet-reviewer.sh path/to/casefreeze.wasm path/to/casefreeze-binary
# shellcheck source=testnet-lib.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-lib.sh"

fund three
stellar keys generate "$RUN-spare" >/dev/null 2>&1 || die "no spare key"
SPARE=$(addr spare)
cp "$WASM" casefreeze.wasm
echo "the answer" >decision.txt
AFTER="$ONE,$TWO,$(addr three)"

# person <env variable> <name>: only that key is on the computer.
person() {
  unset CASEFREEZE_OFFICER_KEY CASEFREEZE_SECOND_KEY CASEFREEZE_ISSUER_KEY CASEFREEZE_REVIEWER_KEY
  [ "$1" = - ] || export "$1=$(secret "$2")"
}
# signer <address> <weight>: on the reviewer's account. Weight 0 takes it off.
signer() { tx stellar tx new set-options --source "$RUN-reviewer" --signer "$1" --signer-weight "$2"; }
# plan <exit code> <text>: what setup would do with this reviewer. It sends nothing.
plan() {
  person CASEFREEZE_ISSUER_KEY issuer
  out=$("$BIN" setup --asset SPARE --officers "$ONE,$TWO" --reviewer "$REVIEWER" --wasm casefreeze.wasm \
    --emergency-window 10m --cooldown 10m --notice 1m --answer-time 10m 2>&1); got=$?
  out=${out//$'\r'/}
  [ "$got" = "$1" ] || die "setup: exit $got, want $1: $out"
  echo "$out" | grep -qF -- "$2" || die "setup lacks '$2': $out"
  echo "ok      setup says: $2"
}
decide=(decide --case 1 --holder "$(addr first)" --decision decision.txt --reject)

echo "--- setup looks at the reviewer's keys"
plan 0 "one key that can sign"
signer "$ONE" 1
plan 2 "would not be independent"

echo "--- a case with an appeal"
person - -
export CASEFREEZE_OFFICER_KEY=$(secret one) CASEFREEZE_SECOND_KEY=$(secret two) CASEFREEZE_ISSUER_KEY=$(secret issuer)
expect 0 "frozen completely" freeze --holder "$(addr first)" --reason reason.txt --order order.txt
tx stellar contract invoke --id "$RULES" --source "$RUN-first" -- appeal --case_id 1 --appeal \
  1111111111111111111111111111111111111111111111111111111111111111
echo "ok      appeal filed"

echo "--- an officer's key on the reviewer's account is not accepted"
person CASEFREEZE_REVIEWER_KEY one
expect 2 "officer's key" "${decide[@]}"
signer "$ONE" 0

echo "--- a spare key is added, then the first key is switched off, as if lost"
signer "$SPARE" 1
plan 0 "Nothing was changed"
echo "$out" | grep -qF "one key that can sign" && die "setup still warns"
tx stellar tx new set-options --source "$RUN-reviewer" --master-weight 0
echo "ok      only the spare counts now"

echo "--- only the spare key answers the appeal"
person CASEFREEZE_REVIEWER_KEY reviewer
expect 2 "does not sign for" "${decide[@]}"
person CASEFREEZE_REVIEWER_KEY stranger
expect 2 "does not sign for" "${decide[@]}"
person CASEFREEZE_REVIEWER_KEY spare
expect 0 "can send again" "${decide[@]}"

echo "--- the spare key also co-signs a change of officers"
person - -
expect 0 "Nothing is changed yet" prepare-officers --officer "$ONE" --second "$TWO" --officers "$AFTER" --out change.txt
approve=(approve-officers --request change.txt --officers "$AFTER" --sign)
person CASEFREEZE_SECOND_KEY two
expect 0 "still to sign" "${approve[@]}"
person CASEFREEZE_REVIEWER_KEY reviewer
expect 2 "does not sign for" "${approve[@]}"
person CASEFREEZE_REVIEWER_KEY spare
expect 0 "still to sign" "${approve[@]}"
person CASEFREEZE_OFFICER_KEY three
expect 0 "Everyone has signed" "${approve[@]}"
person CASEFREEZE_OFFICER_KEY one
expect 0 "Changed." submit-officers --request change.txt
echo "DONE"
