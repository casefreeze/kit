#!/usr/bin/env bash
# A holder that is a contract, as a smart wallet or a vault is, on testnet with `casefreeze`: freeze,
# watch, appeal, decide, take back and release. The contract used is the test one in the contracts
# repository (contracts/test-holder), which anyone can call. Throwaway keys and test tokens only.
#
#   scripts/testnet-holder.sh path/to/casefreeze.wasm path/to/casefreeze-binary path/to/test_holder.wasm
[ -f "$3" ] || { echo "usage: $0 casefreeze.wasm casefreeze-binary test_holder.wasm" >&2; exit 2; }
HOLDER_WASM=$(cd "$(dirname "$3")" && pwd)/$(basename "$3")
# shellcheck source=testnet-lib.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-lib.sh"

for try in 1 2 3; do
  VAULT=$(stellar contract deploy --wasm "$HOLDER_WASM" --source "$RUN-first" 2>/tmp/$RUN-vault.log) && break
  [ "$try" = 3 ] && { cat /tmp/$RUN-vault.log >&2; die "holder contract"; }
  sleep 10
done
echo "holder contract: $VAULT"
tx stellar contract invoke --id "$SAC" --source "$RUN-first" -- transfer --from "$(addr first)" --to "$VAULT" --amount $((50*U))

call() { local who=$1 id=$2; shift 2; stellar contract invoke --id "$id" --source "$RUN-$who" --send=yes -- "$@" 2>&1; }
pays() { call other "$VAULT" send --token "$SAC" --to "$(addr other)" --amount $U; }
paid() { call other "$SAC" transfer --from "$(addr other)" --to "$VAULT" --amount $U; }
# refuses <what> <command...>: the network must say no, and say it from a contract, not a lost connection.
refuses() {
  local what=$1; shift
  out=$("$@") && die "$what was allowed"
  echo "$out" | grep -qE "Error\((Contract|Auth)" || die "$what failed for another reason: $out"
  echo "ok      $what is refused"
}
holds() {
  got=$(read_vault); [ "$got" = "\"$(($1*U))\"" ] || die "the contract holds $got, want $1"
  echo "ok      the contract holds $1"
}
read_vault() { stellar contract invoke --id "$SAC" --source "$RUN-other" --send=no -- balance --id "$VAULT" 2>/dev/null; }

out=$(pays) || die "the contract could not send before the freeze: $out"
out=$(paid) || die "the contract could not receive before the freeze: $out"
echo "ok      before the freeze the contract sends and receives"
holds 50

echo "--- freeze: no trustline and no offers, so the issuer's key is not needed"
keys one two -
expect 0 "can neither send nor receive" freeze --holder "$VAULT" --reason reason.txt --order order.txt
refuses "sending from the frozen contract" pays
refuses "paying the frozen contract" paid
keys - - issuer
expect 0 "" revoke --holder "$VAULT"
keys - - -
expect 0 "needing attention: 0" watch

echo "--- appeal: the contract has to make the call itself"
# Nobody else can appeal for it. That is a unit test: the Stellar CLI will not sign for a contract address.
out=$(call other "$VAULT" appeal_to --rules "$RULES" --case_id 1 --appeal "$(sha256sum reason.txt | cut -c1-64)") || die "appeal: $out"
echo "ok      the contract appealed"
expect 1 "appeal" watch
echo "the answer" >decision.txt
export CASEFREEZE_REVIEWER_KEY=$(secret reviewer)
expect 0 "stays frozen" decide --case 1 --holder "$VAULT" --decision decision.txt --uphold

echo "--- two officers take tokens back"
sleep 45
keys one two -
expect 0 "" clawback --case 1 --holder "$VAULT" --amount 10
holds 50
expect 0 "" clawback --case 1 --holder "$VAULT" --amount 10 --yes
holds 40

echo "--- release"
expect 0 "can send and receive again" release --case 1 --holder "$VAULT"
out=$(pays) || die "the released contract could not send: $out"
echo "ok      the released contract sends again"
holds 39
keys - - -
expect 0 "open: 0, needing attention: 0" watch
echo "DONE $RULES"
