#!/usr/bin/env bash
# Runs `casefreeze clawback` against a fresh contract on testnet and checks what each holder has
# afterwards. It waits out the contract's one-minute notice period more than once.
#
#   scripts/testnet-clawback.sh path/to/casefreeze.wasm path/to/casefreeze-binary
# shellcheck source=testnet-lib.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-lib.sh"

echo "the answer" >decision.txt
documents="--reason reason.txt --order order.txt"
# cases <officer> <second> <issuer> <reviewer>: names, or - for none.
cases() {
  keys "$1" "$2" "$3"
  [ "$4" = - ] || export CASEFREEZE_REVIEWER_KEY=$(secret "$4")
}
# balance <name>: what the holder has of the token. Horizon is used only to report.
balance() {
  for try in 1 2 3 4 5; do
    curl -sf -m 30 "https://horizon-testnet.stellar.org/accounts/$(addr "$1")" |
      python3 -c 'import sys,json; print([b["balance"] for b in json.load(sys.stdin)["balances"] if b.get("asset_code")=="FAIR"][0])' 2>/dev/null && return 0
    sleep 8
  done
  die "could not read the balance of $1"
}
has() {
  [ "$(balance "$1")" = "$2" ] || die "$1 holds $(balance "$1"), want $2"
  echo "ok      $1 holds $2"
}
# taken <case> <amount in the smallest unit>
taken() {
  read_ case --case_id "$1" | grep -qE "\"taken\":\"?$2\"?[,}]" || die "case $1: $(read_ case --case_id "$1")"
  echo "ok      case $1 records $2 taken"
}
notice() { echo "... waiting out the notice period"; sleep 70; }

echo "--- no order, nothing to take"
cases one - - -
expect 1 "NOT complete" freeze --holder "$(addr first)" --reason reason.txt
cases - - - -
expect 2 "has an order" clawback --case 1 --holder "$(addr first)" --amount 5

echo "--- not before the notice period, and not what offers hold"
cases one two - -
expect 1 "NOT complete" freeze --holder "$(addr second)" $documents
expect 2 "it ends" clawback --case 2 --holder "$(addr second)" --amount 5 --yes
has second 100.0000000
notice
cases - - - -
expect 2 "held by open offers" clawback --case 2 --holder "$(addr second)" --amount 95
cases - - issuer -
expect 0 "frozen completely" revoke --holder "$(addr second)"
cases - - - -
expect 0 "Nothing was taken" clawback --case 2 --holder "$(addr second)" --amount 95
has second 100.0000000

echo "--- two officers take on one computer, once"
cases one two - -
expect 0 "taken 25.5000000 FAIR" clawback --case 2 --holder "$(addr second)" --amount 25.5 --yes
has second 74.5000000
taken 2 255000000
expect 2 "already been taken" clawback --case 2 --holder "$(addr second)" --amount 25.5 --yes
expect 2 "has only 74.5000000" clawback --case 2 --holder "$(addr second)" --amount 1000 --another --yes
has second 74.5000000

echo "--- two officers take from two computers"
cases one two issuer -
expect 0 "frozen completely" freeze --holder "$(addr other)" $documents
notice
cases - - - -
expect 0 "Nothing is taken yet" prepare-clawback --officer "$ONE" --second "$TWO" --case 3 --holder "$(addr other)" --amount 40 --out take.txt
cases - two - -
expect 2 "nothing was signed" approve --request take.txt --holder "$(addr other)" --amount 4 --sign
expect 0 "Signed" approve --request take.txt --holder "$(addr other)" --amount 40 --sign
cases one - - -
expect 0 "taken 40.0000000 FAIR" submit --request take.txt
has other 60.0000000
expect 2 "already been taken" submit --request take.txt
expect 2 "already been used" submit --request take.txt --another
has other 60.0000000
taken 3 400000000

echo "--- an unanswered appeal holds it back"
cases two - - -
expect 1 "NOT complete" confirm --case 1 --holder "$(addr first)" $documents
cases - - issuer -
expect 0 "frozen completely" revoke --holder "$(addr first)"
tx stellar contract invoke --id "$RULES" --source "$RUN-first" -- appeal --case_id 1 --appeal "$(sha256sum decision.txt | cut -c1-64)"
notice
cases one two - -
expect 2 "appeal has no answer" clawback --case 1 --holder "$(addr first)" --amount 10 --yes
has first 100.0000000
cases - - - reviewer
expect 0 "the answer is recorded" decide --case 1 --holder "$(addr first)" --decision decision.txt --uphold
cases one two - -
expect 0 "taken 10.0000000 FAIR" clawback --case 1 --holder "$(addr first)" --amount 10 --yes
has first 90.0000000
echo "DONE"
