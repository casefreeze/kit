#!/usr/bin/env bash
# Runs `casefreeze confirm`, `release` and `decide` against a fresh contract on testnet and checks
# what the chain says afterwards.
#
#   scripts/testnet-cases.sh path/to/casefreeze.wasm path/to/casefreeze-binary
# shellcheck source=testnet-lib.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-lib.sh"

echo "the appeal" >appeal.txt
echo "the answer" >decision.txt
documents="--reason reason.txt --order order.txt"
# cases <officer> <second> <issuer> <reviewer>: names, or - for none.
cases() {
  keys "$1" "$2" "$3"
  [ "$4" = - ] || export CASEFREEZE_REVIEWER_KEY=$(secret "$4")
}
# A frozen holder cannot pay anyone, so a payment that goes through shows they can send again.
sends() {
  tx stellar tx new payment --source "$RUN-$1" --destination "$ISSUER" --asset "$ASSET" --amount $U
  echo "ok      $1 can send again"
}
appeals() {
  tx stellar contract invoke --id "$RULES" --source "$RUN-$1" -- appeal --case_id "$2" --appeal "$(sha256sum appeal.txt | cut -c1-64)"
}
ended() { read_ case --case_id "$1" | grep -qF "\"ending\":$2" || die "case $1 did not end as $2: $(read_ case --case_id "$1")"; }

echo "--- a second officer confirms"
cases one - - -
expect 1 "NOT complete" freeze --holder "$(addr first)" --reason reason.txt
cases two - - -
expect 2 "another holder" confirm --case 1 --holder "$(addr second)" $documents
expect 2 "not the reason document" confirm --case 1 --holder "$(addr first)" --reason order.txt --order order.txt
cases one - - -
expect 2 "second, different officer" confirm --case 1 --holder "$(addr first)" $documents
cases two - - -
# Still not complete: nobody has sent the full revoke, and confirm says so.
expect 1 "NOT complete" confirm --case 1 --holder "$(addr first)" $documents
read_ case --case_id 1 | grep -qF "\"order\":\"$(sha256sum order.txt | cut -c1-64)\"" || die "case 1 has no order"
echo "ok      case 1 holds the order"
cases - - issuer -
expect 0 "frozen completely" revoke --holder "$(addr first)"

echo "--- two officers release on one computer"
cases one - - -
expect 2 "CASEFREEZE_SECOND_KEY" release --case 1 --holder "$(addr first)"
cases one two - -
expect 0 "can send again" release --case 1 --holder "$(addr first)"
ended 1 3
sends first
expect 2 "already closed" release --case 1 --holder "$(addr first)"

echo "--- two officers release from two computers"
cases one two issuer -
expect 0 "frozen completely" freeze --holder "$(addr second)" $documents
cases - - - -
expect 2 "another holder" prepare-release --officer "$ONE" --second "$TWO" --case 2 --holder "$(addr first)" --out release.txt
expect 0 "Nothing is released yet" prepare-release --officer "$ONE" --second "$TWO" --case 2 --holder "$(addr second)" --out release.txt
cases - two - -
expect 2 "nothing was signed" approve --request release.txt --holder "$(addr first)" --sign
expect 0 "Signed" approve --request release.txt --holder "$(addr second)" --sign
cases one - - -
expect 0 "can send again" submit --request release.txt
ended 2 3
sends second

echo "--- the reviewer rejects a freeze"
cases one - issuer -
expect 0 "frozen completely" freeze --holder "$(addr other)" --reason reason.txt
cases - - - reviewer
expect 2 "no appeal" decide --case 3 --holder "$(addr other)" --decision decision.txt --reject
appeals other 3
cases - - - stranger
expect 2 "only the reviewer" decide --case 3 --holder "$(addr other)" --decision decision.txt --reject
cases - - - reviewer
expect 0 "can send again" decide --case 3 --holder "$(addr other)" --decision decision.txt --reject
ended 3 4
sends other

echo "--- a court order stands although the reviewer disagrees"
cases one two issuer -
expect 0 "frozen completely" freeze --holder "$(addr first)" $documents --court
appeals first 4
cases - - - reviewer
expect 0 "from a court" decide --case 4 --holder "$(addr first)" --decision decision.txt --reject
ended 4 0
cases one two - -
expect 0 "can send again" release --case 4 --holder "$(addr first)"
sends first

echo "--- watch sees nothing to do"
cases - - - -
expect 0 "open: 0, needing attention: 0" watch
echo "DONE"
