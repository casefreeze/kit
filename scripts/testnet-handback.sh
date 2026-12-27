#!/usr/bin/env bash
# Changes the officers of a token on testnet: two officers and the reviewer give it back to the issuer,
# each with only their own key, and the issuer runs `casefreeze setup` with other officers.
#
#   scripts/testnet-handback.sh path/to/casefreeze.wasm path/to/casefreeze-binary
# shellcheck source=testnet-common.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-common.sh"

fund issuer one two three four reviewer spare holder other
ISSUER=$(addr issuer); ONE=$(addr one); TWO=$(addr two); THREE=$(addr three); FOUR=$(addr four); HOLDER=$(addr holder)
ASSET="FAIR:$ISSUER"
echo "why they were frozen" >reason.txt
settings=(--asset FAIR --reviewer "$(addr reviewer)" --wasm "$WASM" --emergency-window 10m --cooldown 10m --answer-time 10m --yes)

# computer [<variable> <name>]...: the only keys on the computer now in use.
computer() {
  unset CASEFREEZE_OFFICER_KEY CASEFREEZE_SECOND_KEY CASEFREEZE_ISSUER_KEY CASEFREEZE_REVIEWER_KEY
  while [ $# -gt 0 ]; do export "CASEFREEZE_$1_KEY=$(secret "$2")"; shift 2; done
}

echo "--- the first officers"
computer ISSUER issuer
run 0 "Set up." setup "${settings[@]}" --officers "$ONE,$TWO,$THREE"
OLD=$(rules_of)
SAC=$(stellar contract id asset --asset "$ASSET")
for h in holder other; do
  tx stellar tx new change-trust --source "$RUN-$h" --line "$ASSET"
  tx stellar tx new payment --source "$RUN-issuer" --destination "$(addr $h)" --asset "$ASSET" --amount $((100*U))
done
# The reviewer signs with a spare key on their account, and not with the first one.
tx stellar tx new set-options --source "$RUN-reviewer" --signer "$(addr spare)" --signer-weight 1
prepare=(prepare-hand-back --contract "$OLD" --officer "$ONE" --second "$TWO")

echo "--- not while a case is open"
computer OFFICER one ISSUER issuer
run 0 "frozen completely" freeze --contract "$OLD" --holder "$HOLDER" --reason reason.txt
computer
run 2 "each has to be closed first" "${prepare[@]}" --out early.txt
[ -e early.txt ] && die "a request was written"
computer OFFICER one SECOND two
run 0 "can send again" release --contract "$OLD" --case 1 --holder "$HOLDER"

echo "--- two officers and the reviewer, on three computers"
computer
run 0 "Nothing is handed back yet" "${prepare[@]}" --out back.txt
approve=(approve --contract "$OLD" --request back.txt)
computer SECOND two
run 2 "nothing was signed" "${approve[@]}" --asset "FAIR:$ONE" --sign
run 0 "who has not signed yet" "${approve[@]}" --asset "$ASSET" --sign
computer OFFICER one
run 2 "has not signed" submit --contract "$OLD" --request back.txt
computer REVIEWER three
run 2 "only the second officer and the reviewer" "${approve[@]}" --asset "$ASSET" --sign
computer REVIEWER spare
run 0 "Everyone has signed" "${approve[@]}" --asset "$ASSET" --sign
computer OFFICER one
[ "$(view "$SAC" admin)" = "\"$OLD\"" ] || die "the token moved before it was handed back"
run 0 "Handed back" submit --contract "$OLD" --request back.txt
[ "$(view "$SAC" admin)" = "\"$ISSUER\"" ] || die "the token's admin is $(view "$SAC" admin)"
echo "ok      the token takes orders from its issuer"

echo "--- the old contract can do nothing more"
run 2 "does not run the token any more" freeze --contract "$OLD" --holder "$(addr other)" --reason reason.txt
run 2 "does not run the token any more" "${prepare[@]}" --out again.txt
run 2 "casefreeze: hand_back:" submit --contract "$OLD" --request back.txt

echo "--- other officers"
computer ISSUER issuer
run 0 "Set up." setup "${settings[@]}" --officers "$ONE,$THREE,$FOUR"
NEW=$(rules_of)
[ "$NEW" != "$OLD" ] || die "it is the same contract"
[ "$(view "$SAC" admin)" = "\"$NEW\"" ] || die "the token's admin is $(view "$SAC" admin)"
computer OFFICER two
run 2 "not an officer" freeze --contract "$NEW" --holder "$HOLDER" --reason reason.txt
computer OFFICER four ISSUER issuer
run 0 "frozen completely" freeze --contract "$NEW" --holder "$HOLDER" --reason reason.txt
computer
run 1 "$NEW" status --asset "$ASSET" --holder "$HOLDER"
view "$OLD" case --case_id 1 | grep -qF "\"holder\":\"$HOLDER\"" || die "the old case cannot be read"
echo "ok      the old case can still be read"
echo "DONE"
