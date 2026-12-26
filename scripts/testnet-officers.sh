#!/usr/bin/env bash
# Changes the officers of a fresh contract on testnet with `casefreeze`, each person signing with only
# their own key, and checks what the chain says before and after. Throwaway keys and test tokens
# only; the keys are never printed.
#
#   scripts/testnet-officers.sh path/to/casefreeze.wasm path/to/casefreeze-binary
# shellcheck source=testnet-lib.sh
. "$(cd "$(dirname "$0")" && pwd)/testnet-lib.sh"

fund three four
THREE=$(addr three); FOUR=$(addr four)
# Officer two leaves; three and four join. So two, the reviewer, three and four all have to sign.
AFTER="$ONE,$THREE,$FOUR"

# person <env variable> <name>: only that key is on the computer.
person() {
  unset CASEFREEZE_OFFICER_KEY CASEFREEZE_SECOND_KEY CASEFREEZE_ISSUER_KEY CASEFREEZE_REVIEWER_KEY
  [ "$1" = - ] || export "$1=$(secret "$2")"
}
# officers <name>...: what the contract lists now, checked against these.
officers() {
  for try in 1 2 3 4 5; do
    config=$(read_ config) && [ -n "$config" ] && break
    sleep 8
  done
  listed=$(echo "$config" | python3 -c 'import sys,json; print(" ".join(sorted(json.load(sys.stdin)["officers"])))')
  wanted=$(for n in "$@"; do addr "$n"; done | sort | tr '\n' ' ')
  [ "$listed " = "$wanted" ] || die "officers are $listed, want $wanted"
  echo "ok      officers: $*"
}
approve=(approve-officers --request change.txt --officers "$AFTER")

echo "--- a list the contract would refuse stops before anyone signs"
person - -
expect 2 "two or more different officers" prepare-officers --officer "$ONE" --second "$TWO" --officers "$ONE" --out short.txt
[ ! -e short.txt ] || die "a file was written"

echo "--- the first officer writes the change with no key"
expect 0 "Nothing is changed yet" prepare-officers --officer "$ONE" --second "$TWO" --officers "$AFTER" --out change.txt

echo "--- a wrong list, and sending too early, are stopped"
person CASEFREEZE_SECOND_KEY two
expect 2 "not the officers you named" approve-officers --request change.txt --officers "$ONE,$THREE" --sign
person CASEFREEZE_OFFICER_KEY one
expect 2 "not everyone has signed" submit-officers --request change.txt
officers one two

echo "--- each of the four signs with their own key only"
person CASEFREEZE_SECOND_KEY two
expect 0 "still to sign" "${approve[@]}" --sign
person CASEFREEZE_REVIEWER_KEY reviewer
expect 0 "still to sign" "${approve[@]}" --sign
person CASEFREEZE_OFFICER_KEY three
expect 0 "still to sign" "${approve[@]}" --sign
person CASEFREEZE_OFFICER_KEY stranger
expect 2 "does not ask" "${approve[@]}" --sign
person CASEFREEZE_OFFICER_KEY four
expect 0 "Everyone has signed" "${approve[@]}" --sign

echo "--- the first officer sends it"
person CASEFREEZE_OFFICER_KEY one
expect 0 "Changed." submit-officers --request change.txt
officers one three four

echo "--- the same file cannot be used again"
expect 2 "not an officer" submit-officers --request change.txt

echo "--- who can act now"
person CASEFREEZE_OFFICER_KEY two
expect 2 "not an officer" freeze --holder "$(addr first)" --reason reason.txt
count 0
person CASEFREEZE_OFFICER_KEY four
expect 1 "NOT complete" freeze --holder "$(addr first)" --reason reason.txt
count 1
echo "DONE"
