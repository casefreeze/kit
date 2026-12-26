# CaseFreeze kit

A command line, written in Go, for issuers and holders. Testnet only. Not audited.

**`watch` works. No other command is built yet.**

## The problem

Very little happens by itself in [CaseFreeze](https://github.com/casefreeze/contracts). A freeze through Stellar's
asset contract leaves the holder's sell offers open until the issuer also sends a full revoke. An unconfirmed freeze
stays until somebody lifts it. An appeal waits until the reviewer answers. An issuer using its own key to go around
the rules goes unnoticed unless somebody looks.

## `watch`: what needs a person

It reads every case on testnet and lists the open ones that need somebody. It only reads, so it needs no key.

```sh
go run ./cmd/casefreeze watch --contract <rules contract address>
```

Output from a testnet run on 26 December 2026 (holder addresses shortened here):

```text
cases: 7, open: 6, needing attention: 4

case 2  holder GABI…TTAY
  incomplete
      The holder cannot send, but any offers they made earlier can still be taken.
      The issuer's key has to send a full revoke.

case 3  holder GB3K…FEP6
  bypassed
      The holder can send although the case is open, so someone went around the contract.
      If the case still stands, an officer can apply it again with refreeze.

case 4  holder GC3S…KNEP
  appeal waiting
      The holder appealed and the reviewer has not answered.

case 5  holder GCGA…66YK
  expired
      No order arrived in time. The holder stays frozen until someone calls release_expired.
```

| Exit code | Meaning |
|---|---|
| 0 | nothing needs attention |
| 1 | something does |
| 2 | it could not check |

A read that fails is never treated as "all fine": the whole check fails with exit 2. That makes it safe to run on a
schedule and alert on anything but 0. `watch` does not schedule itself.

## How it works

```mermaid
flowchart LR
    W[watch] --> C[chain]
    C -->|simulated calls| R[rules contract]
    C -->|simulated calls| T[asset contract]
    C -->|ledger entries| L[holder trustlines]
```

```text
cmd/casefreeze/   the command line: flags and printing
chain/            reads the contract and trustlines through Stellar RPC
watch/            the warning rules, and the scan over every case
contract/         the case rules contract: data and calls
trustline/        how far a holder can still use the token
internal/fakerpc/ a stand-in RPC server for tests
```

## Checking it

```sh
go test ./...
```

The tests need no network. Some of them read answers the real contract gave on testnet, saved in `chain/testdata`.
To make new ones, build the [contract](https://github.com/casefreeze/contracts) and run, with the Stellar CLI
installed:

```sh
scripts/testnet-watch.sh path/to/casefreeze.wasm
```

It puts seven holders in every state `watch` knows and prints what `watch` should then report.

## Limits

- It reads every case ever opened, one at a time. This will be slow with many cases.
- Reading a case whose storage has been archived is not tested.
- A holder that is a contract is tested against the stand-in server only, not on testnet.
- It needs a contract that has the `config` call. Older testnet deployments do not.

## Still to build

Complete freeze, confirm, release, take back, appeal, decide, and a holder's status in plain words.
Plan: [ROADMAP.md](ROADMAP.md).
