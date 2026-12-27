#!/usr/bin/env bash
# Runs the holder's commands, `status`, `appeal` and `release-late`, against a fresh contract on
# testnet. Each holder starts with nothing but their address, their token and their own key.
#
#   scripts/testnet-appeal.sh path/to/casefreeze.wasm path/to/casefreeze-binary
EMERGENCY=150
ANSWER=150
# shellcheck source=testnet-lib.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-lib.sh"

echo "the appeal" >appeal.txt
echo "the answer" >decision.txt
documents="--reason reason.txt --order order.txt"
# holds <name>: only this account's key is set, as the holder's.
holds() { keys - - -; export CASEFREEZE_HOLDER_KEY=$(secret "$1"); }
officers() { unset CASEFREEZE_HOLDER_KEY; keys one two issuer; }
sends() {
  tx stellar tx new payment --source "$RUN-$1" --destination "$ISSUER" --asset "$ASSET" --amount $U
  echo "ok      $1 can send again"
}
ended() { read_ case --case_id "$1" | grep -qF "\"ending\":$2" || die "case $1 did not end as $2: $(read_ case --case_id "$1")"; }
# asks <exit code> <text> <holder>: status with the token alone, not the contract.
asks() {
  patiently status --asset "$ASSET" --holder "$(addr "$3")"
  echo "$out" | sed 's/^/    /'
  [ "$got" = "$1" ] || die "exit $got, want $1: status of $3"
  echo "$out" | grep -qF "$2" || die "status of $3 lacks '$2'"
}

echo "--- a holder who is not frozen"
keys - - -
asks 0 "Not frozen" first

echo "--- one is frozen without an order, one with"
officers
expect 0 "frozen completely" freeze --holder "$(addr first)" --reason reason.txt
expect 0 "frozen completely" freeze --holder "$(addr second)" $documents
holds first
asks 1 "$RULES --case 1 --appeal FILE" first
expect 2 "the officers have until" release-late --case 1 --holder "$(addr first)"

echo "--- the second holder appeals"
expect 2 "another holder" appeal --case 2 --appeal appeal.txt
holds second
asks 1 "can appeal, once" second
expect 2 "has not appealed" release-late --case 2 --holder "$(addr second)"
expect 0 "the appeal is on case 2" appeal --case 2 --appeal appeal.txt
read_ case --case_id 2 | grep -qF "\"appeal\":\"$(sha256sum appeal.txt | cut -c1-64)\"" || die "case 2 has no appeal"
expect 2 "one appeal for each case" appeal --case 2 --appeal appeal.txt
expect 2 "the reviewer has until" release-late --case 2 --holder "$(addr second)"

echo "--- a court order: the appeal goes on record and nothing runs out"
officers
expect 0 "frozen completely" freeze --holder "$(addr other)" $documents --court
holds other
expect 0 "the appeal is on case 3" appeal --case 3 --appeal appeal.txt
asks 1 "Only two officers" other
expect 2 "from a court" release-late --case 3 --holder "$(addr other)"

echo "--- waiting for both times to run out"
sleep $((ANSWER + 15))
holds stranger
asks 1 "release-late" first
expect 0 "can send again" release-late --case 1 --holder "$(addr first)"
ended 1 1
sends first
holds second
asks 1 "release-late" second
expect 0 "can send again" release-late --case 2 --holder "$(addr second)"
ended 2 5
sends second
asks 0 "Not frozen" second
expect 2 "already closed" release-late --case 2 --holder "$(addr second)"
echo "DONE"
