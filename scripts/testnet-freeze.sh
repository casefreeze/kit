#!/usr/bin/env bash
# Runs `casefreeze freeze` and `casefreeze revoke` against a fresh contract on testnet and checks what
# the chain says afterwards. Throwaway keys and test tokens only; the keys are never printed.
#
#   scripts/testnet-freeze.sh path/to/casefreeze.wasm path/to/casefreeze-binary
# shellcheck source=testnet-lib.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-lib.sh"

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
# Once the holder is released the contract would allow a new case, and the network itself still refuses
# the signature it has seen.
keys one two -
expect 0 "can send again" release --case 3 --holder "$(addr other)"
keys one - issuer
expect 2 "approval has already been used" submit $request
count 3

echo "--- watch sees nothing to do"
keys - - -
expect 0 "open: 2, needing attention: 0" watch
echo "DONE"
