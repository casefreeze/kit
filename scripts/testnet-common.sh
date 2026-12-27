# What every testnet check starts from: source it, do not run it. It takes the script's two
# arguments, the contract's wasm and the casefreeze binary. Throwaway keys and test tokens only;
# the keys are never printed.
export PATH=$HOME/.cargo/bin:$HOME/.local/bin:$PATH
export STELLAR_NETWORK=testnet
# Lets a Windows binary run from WSL see the keys.
export WSLENV=CASEFREEZE_OFFICER_KEY:CASEFREEZE_SECOND_KEY:CASEFREEZE_ISSUER_KEY:CASEFREEZE_REVIEWER_KEY:CASEFREEZE_HOLDER_KEY
ROOT=$(cd "$(dirname "$0")/.." && pwd)
WASM=$1
[ -f "$WASM" ] && [ -x "$2" ] || { echo "usage: $0 casefreeze.wasm casefreeze-binary" >&2; exit 2; }
# Both are made absolute, because the checks run in a folder of their own.
WASM=$(cd "$(dirname "$WASM")" && pwd)/$(basename "$WASM")
BIN=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
WORK=$(mktemp -d "$ROOT/tmp.XXXXXX")
trap 'rm -rf "$WORK"' EXIT
cd "$WORK" || exit 1
die() { echo "STOPPED: $*" >&2; exit 1; }
U=10000000
RUN=cf$(date +%s)$$

# fund <name>...: new accounts with test XLM.
fund() {
  for n in "$@"; do
    stellar keys generate "$RUN-$n" --fund >/tmp/$RUN-$n.log 2>&1 &
  done
  wait
  # The faucet now and then drops a request, so make sure each account is really there.
  for n in "$@"; do
    for try in 1 2 3 4 5; do
      code=$(curl -s -m 30 -o /dev/null -w '%{http_code}' "https://horizon-testnet.stellar.org/accounts/$(stellar keys address "$RUN-$n")")
      [ "$code" = 200 ] && break
      [ "$try" = 5 ] && die "could not fund $n"
      stellar keys fund "$RUN-$n" >/dev/null 2>&1
      sleep 5
    done
  done
}
addr() { stellar keys address "$RUN-$1"; }
secret() { stellar keys secret "$RUN-$1"; }
# Setup only: retried, because the connection to testnet drops now and then.
tx() {
  for try in 1 2 3 4; do
    out=$("$@" 2>&1) && return 0
    sleep 8
  done
  echo "$out" >&2; die "setup"
}
# patiently <arguments>: runs casefreeze, leaving $out and $got. The public server now and then fails to run
# a simulation, before anything is sent, so only that is tried again.
patiently() {
  for try in 1 2 3 4; do
    out=$("$BIN" "$@" 2>&1); got=$?
    echo "$out" | grep -qF "asking the RPC server: [-32004]" || return 0
    sleep 8
  done
}
# run <exit code> <text it must say> <casefreeze arguments...>
run() {
  local code=$1 want=$2; shift 2
  patiently "$@"
  out=${out//$'\r'/}
  echo "$out" | sed 's/^/    /'
  [ "$got" = "$code" ] || die "exit $got, want $code: $1"
  echo "$out" | grep -qF -- "$want" || die "output lacks '$want': $1"
}
# view <contract> <function> [arguments...]: what a contract says, asked by the account named holder.
view() {
  local id=$1; shift
  for try in 1 2 3 4 5; do
    stellar contract invoke --id "$id" --source "$RUN-holder" --send=no -- "$@" 2>/dev/null && return 0
    sleep 8
  done
  die "could not read $1"
}
# rules_of: the contract that the setup just run printed.
rules_of() { echo "$out" | sed -n 's/.*The rules contract is //p'; }
