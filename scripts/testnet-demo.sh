#!/usr/bin/env bash
# Makes the example cases the public record shows, on testnet, with `casefreeze`. The cases are made
# up: throwaway accounts and a test token called DEMO. The times are ones a real issuer might choose.
# Run it again after testnet is reset, or when the contract's storage has run out (90 days from the
# last change), and put the new contract in the record's publish workflow.
#
#   scripts/testnet-demo.sh path/to/casefreeze.wasm path/to/casefreeze-binary
# shellcheck source=testnet-common.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-common.sh"

holders="released won refused waiting withdrawn held direct"
fund issuer one two three reviewer $holders
ISSUER=$(addr issuer); ONE=$(addr one); TWO=$(addr two); REVIEWER=$(addr reviewer)
cp "$WASM" casefreeze.wasm

export CASEFREEZE_ISSUER_KEY=$(secret issuer)
out=$("$BIN" setup --asset DEMO --officers "$ONE,$TWO,$(addr three)" --reviewer "$REVIEWER" --wasm casefreeze.wasm \
  --emergency-window 72h --cooldown 168h --answer-time 120h --yes 2>&1) || { echo "$out" >&2; die "setup"; }
RULES=$(echo "$out" | grep -F "rules contract is" | grep -o 'C[A-Z2-7]\{55\}')
[ -n "$RULES" ] || die "no contract in: $out"
echo "contract: $RULES"
for h in $holders; do
  tx stellar tx new change-trust --source "$RUN-$h" --line "DEMO:$ISSUER"
  tx stellar tx new payment --source "$RUN-issuer" --destination "$(addr $h)" --asset "DEMO:$ISSUER" --amount $((100*U))
done

# run <expected exit> <command...>: with all the keys, since this is one computer playing everybody.
run() {
  local want=$1 got; shift
  out=$("$BIN" "$@" --contract "$RULES" 2>&1); got=$?
  [ "$got" = "$want" ] || die "exit $got, want $want: $*: $out"
  echo "ok      $1 $2 $3"
}
export CASEFREEZE_OFFICER_KEY=$(secret one) CASEFREEZE_SECOND_KEY=$(secret two) CASEFREEZE_REVIEWER_KEY=$(secret reviewer)
print() { sha256sum "$1" | cut -c1-64; }
call() { local who=$1; shift; tx stellar contract invoke --id "$RULES" --source "$RUN-$who" --send=yes -- "$@"; }
# ordered <case> <name>: a complete freeze with an order.
ordered() {
  echo "reason for example case $1" >"reason$1.txt"; echo "order for example case $1" >"order$1.txt"
  run 0 freeze --holder "$(addr "$2")" --reason "reason$1.txt" --order "order$1.txt"
}
appeal() { echo "appeal in example case $1" >"appeal$1.txt"; call "$2" appeal --case_id "$1" --appeal "$(print "appeal$1.txt")"; }
decide() { echo "answer in example case $1" >"answer$1.txt"; run 0 decide --case "$1" --holder "$(addr "$2")" --decision "answer$1.txt" "$3"; }

ordered 1 released; run 0 release --case 1 --holder "$(addr released)"
ordered 2 won; appeal 2 won; decide 2 won --reject
ordered 3 refused; appeal 3 refused; decide 3 refused --uphold
echo "reason for example case 4" >reason4.txt
run 0 freeze --holder "$(addr withdrawn)" --reason reason4.txt
call one withdraw --officer "$ONE" --case_id 4
ordered 5 waiting; appeal 5 waiting
# The issuer stops this one for a reason of its own too, so the release leaves it stopped.
ordered 6 held; echo "the issuer's own reason in example case 6" >other6.txt
run 0 hold --holder "$(addr held)" --reason other6.txt
run 0 release --case 6 --holder "$(addr held)"
# The issuer's own key can still freeze with no case. The record shows that too.
tx stellar tx new set-trustline-flags --source "$RUN-issuer" --trustor "$(addr direct)" --asset "DEMO:$ISSUER" \
  --clear-authorize --clear-authorize-to-maintain-liabilities
echo "ok      the issuer froze one account with no case"
echo "ok      6 cases, 2 open"
echo "DONE $RULES"
