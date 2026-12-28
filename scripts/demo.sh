#!/usr/bin/env bash
# One command that shows what CaseFreeze does, from a freeze to the holder getting free again, on
# testnet. The people and the token are made up and the keys are thrown away afterwards.
#
#   bash scripts/demo.sh
#
# Needs Go, Rust, the Stellar CLI and Linux or WSL, and the contracts repository next to this one
# (or its folder in CASEFREEZE_CONTRACTS).
export PATH=$HOME/.cargo/bin:$HOME/.local/bin:$PATH
export CARGO_TARGET_DIR=${CARGO_TARGET_DIR:-$HOME/casefreeze-target}
HERE=$(cd "$(dirname "$0")" && pwd)
CONTRACTS=${CASEFREEZE_CONTRACTS:-$HERE/../../contracts}
[ -d "$CONTRACTS/contracts/freeze" ] || {
  echo "clone https://github.com/casefreeze/contracts next to the kit, or set CASEFREEZE_CONTRACTS" >&2; exit 2; }
for tool in stellar cargo go curl; do
  command -v "$tool" >/dev/null || { echo "install $tool first" >&2; exit 2; }
done

BUILD=$(mktemp -d)
trap 'rm -rf "$BUILD"' EXIT
echo "Building the contract and the command line. The first time takes several minutes."
(cd "$CONTRACTS/contracts/freeze" && stellar contract build) >"$BUILD/build.log" 2>&1 ||
  { tail -20 "$BUILD/build.log" >&2; exit 1; }
(cd "$HERE/.." && go build -o "$BUILD/casefreeze" ./cmd/casefreeze) || exit 1

set -- "$CARGO_TARGET_DIR/wasm32v1-none/release/casefreeze.wasm" "$BUILD/casefreeze"
# shellcheck source=testnet-common.sh
. "$HERE/testnet-common.sh"

people="issuer one two reviewer holder friend"
cleanup() {
  for n in $people; do stellar keys rm "$RUN-$n" --force >/dev/null 2>&1; rm -f "/tmp/$RUN-$n.log"; done
  rm -rf "$WORK" "$BUILD"
}
trap cleanup EXIT

step() { printf '\n== %s\n' "$*"; }
note() { printf '   %s\n' "$*"; }
# kit <expected exit> <command...>: runs casefreeze and shows what it says.
kit() {
  local want=$1 got out; shift
  out=$("$BIN" "$@" --contract "$RULES" 2>&1); got=$?
  echo "$out" | sed 's/^/   | /'
  [ "$got" = "$want" ] || die "casefreeze $1 did not do what the demo expects. Testnet may be busy: run it again."
}
# refused <expected error> <command...>: the command must fail, and for that reason.
refused() {
  local want=$1 out; shift
  for _ in 1 2 3 4; do
    out=$("$@" 2>&1) && die "this should have been refused"
    echo "$out" | grep -qF "$want" && { note "refused by the network: $want"; return 0; }
    sleep 8
  done
  die "failed for another reason: $(echo "$out" | tail -3)"
}
send() { stellar tx new payment --source "$RUN-holder" --destination "$(addr friend)" --asset "DEMO:$ISSUER" --amount $U; }

step "1. Six new testnet accounts: an issuer, two officers, a reviewer, a holder and a friend"
fund $people
ISSUER=$(addr issuer); ONE=$(addr one); TWO=$(addr two); REVIEWER=$(addr reviewer); HOLDER=$(addr holder)
export CASEFREEZE_ISSUER_KEY=$(secret issuer) CASEFREEZE_OFFICER_KEY=$(secret one)
export CASEFREEZE_SECOND_KEY=$(secret two) CASEFREEZE_REVIEWER_KEY=$(secret reviewer)

step "2. The issuer of the DEMO token hands the freeze power to a contract"
note "It names the officers, the reviewer for appeals and the time limits."
cp "$WASM" casefreeze.wasm
out=$("$BIN" setup --asset DEMO --officers "$ONE,$TWO" --reviewer "$REVIEWER" --wasm casefreeze.wasm \
  --emergency-window 72h --cooldown 168h --answer-time 336h --yes 2>&1) || { echo "$out" >&2; die "setup"; }
RULES=$(echo "$out" | grep -F "rules contract is" | grep -o 'C[A-Z2-7]\{55\}')
[ -n "$RULES" ] || die "no contract in: $out"
note "rules contract: $RULES"

step "3. The holder gets 100 DEMO and can send it"
for h in holder friend; do
  tx stellar tx new change-trust --source "$RUN-$h" --line "DEMO:$ISSUER"
done
tx stellar tx new payment --source "$RUN-issuer" --destination "$HOLDER" --asset "DEMO:$ISSUER" --amount $((100*U))
tx send
note "sent 1 DEMO to the friend: it worked"

step "4. Two officers freeze the holder, with a reason and an order"
note "The documents stay on this computer. Only their fingerprints go on the network."
echo "made-up reason: the account was reported as taken over" >reason.txt
echo "made-up order: keep it frozen while this is looked at" >order.txt
kit 0 freeze --holder "$HOLDER" --reason reason.txt --order order.txt

step "5. The holder tries to send"
refused SrcNotAuthorized send

step "6. The holder looks up why, from the token alone, and appeals with their own key"
out=$("$BIN" status --asset "DEMO:$ISSUER" --holder "$HOLDER" 2>&1); [ $? = 1 ] || die "status: $out"
echo "$out" | sed 's/^/   | /'
echo "made-up appeal: this account was never taken over" >appeal.txt
CASEFREEZE_HOLDER_KEY=$(secret holder) kit 0 appeal --case 1 --appeal appeal.txt

step "7. The reviewer finds the freeze was wrong"
echo "made-up answer: the report was a mistake" >answer.txt
kit 0 decide --case 1 --holder "$HOLDER" --decision answer.txt --reject

step "8. The holder can send again"
tx send
note "sent 1 DEMO to the friend: it worked"

step "9. The officers cannot simply freeze the holder again"
note "For 168 hours after winning an appeal, only a court order can."
echo "made-up reason: trying again" >again.txt
kit 2 freeze --holder "$HOLDER" --reason again.txt --order order.txt

step "Done. Anyone can check the case, with no key:"
note "https://stellar.expert/explorer/testnet/contract/$RULES"
note "To make its public page, in the record repository:  go run . -new-history -contract $RULES"
