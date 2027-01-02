#!/usr/bin/env bash
# Runs `hold` and `release-held` against a fresh contract on testnet: the issuer's own stop has to
# outlast the case it was made beside, and end when its time is over.
#
#   scripts/testnet-hold.sh path/to/casefreeze.wasm path/to/casefreeze-binary
EMERGENCY=90
# shellcheck source=testnet-lib.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-lib.sh"

echo "the issuer's own reason" >other.txt
pay() { stellar tx new payment --source "$RUN-first" --destination "$ISSUER" --asset "$ASSET" --amount $U; }
sends() { tx pay; echo "ok      the holder can send again"; }
cannot_send() {
  local out
  for try in 1 2 3 4; do
    out=$(pay 2>&1) && die "the holder could still send"
    echo "$out" | grep -qF SrcNotAuthorized && { echo "refused the holder sending"; return 0; }
    sleep 8
  done
  echo "$out" >&2; die "the payment failed, but not for want of authorization"
}
anyone() { keys - - -; export CASEFREEZE_HOLDER_KEY=$(secret stranger); }

echo "--- one holder is frozen with an order, and the issuer stops them for its own reason too"
keys one two issuer
expect 0 "frozen completely" freeze --holder "$(addr first)" --reason reason.txt --order order.txt
expect 2 "needs no hold" hold --holder "$(addr second)" --reason other.txt
expect 0 "the hold is recorded" hold --holder "$(addr first)" --reason other.txt
expect 1 "After the last case closes" status --holder "$(addr first)"

echo "--- closing the case leaves them stopped"
expect 0 "the holder stays stopped" release --case 1 --holder "$(addr first)"
cannot_send
anyone
expect 2 "it runs until" release-held --holder "$(addr first)"
expect 1 "the issuer has a hold" status --holder "$(addr first)"

echo "--- waiting for the hold to end"
sleep $((EMERGENCY + 15))
expect 1 "The hold is over" status --holder "$(addr first)"
expect 1 "hold over" watch
cannot_send
expect 0 "the holder can send again" release-held --holder "$(addr first)"
sends
expect 2 "has no hold" release-held --holder "$(addr first)"
echo "DONE"
