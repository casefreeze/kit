# CaseFreeze kit

A command line, written in Go, for issuers and holders. Testnet only. Not audited.

**Frozen? Start at [For a holder](#for-a-holder). Everything below works on testnet.**

## See it in one command

One freeze from start to finish on testnet, with made-up people and keys that are thrown away: two officers freeze a
holder, the holder's payment is refused, the holder appeals, the reviewer finds the freeze was wrong, the holder sends
again, and a new freeze is refused.

```sh
git clone https://github.com/casefreeze/contracts
git clone https://github.com/casefreeze/kit
cd kit && bash scripts/demo.sh
```

It needs Linux or WSL with Go 1.26, Rust with the `wasm32v1-none` target and the Stellar CLI. It builds both programs
first, so the first run takes longest. On 27 December 2026 a run took three and a half minutes.

## The problem

Very little happens by itself in [CaseFreeze](https://github.com/casefreeze/contracts). A freeze through Stellar's
asset contract leaves the holder's sell offers open until the issuer also sends a full revoke. An unconfirmed freeze
stays until somebody lifts it. An appeal waits until the reviewer answers. An issuer using its own key to go around
the rules goes unnoticed unless somebody looks.

## Get it

**[Download v0.1.0](https://github.com/casefreeze/kit/releases/tag/v0.1.0)**, a test release for Windows, macOS and
Linux. No Go needed: unpack the file for your computer and run `casefreeze` from a terminal.

```sh
tar -xzf casefreeze_linux_amd64.tar.gz
./casefreeze_linux_amd64/casefreeze version
```

On Windows, unzip `casefreeze_windows_amd64.zip` and run `casefreeze.exe`. The programs are not signed, so Windows or
macOS may warn first. `SHA256SUMS` on the release page lists what each file should be.

With Go 1.26 or newer, this does the same:

```sh
go install github.com/casefreeze/kit/cmd/casefreeze@v0.1.0
```

**v0.1.0 was made for the contract as it was before 27 December 2026. Its `setup` does not work with the current one.**
Until the next release, build the newest code with `go install github.com/casefreeze/kit/cmd/casefreeze@main`.

## For a holder

You know your address and your token. `status` finds the rest, and needs no key. These three commands are newer than
v0.1.0, so for now [build the newest code](#get-it).

```sh
casefreeze status --asset FAIR:G... --holder G...
```

It says whether you are frozen, under which case, since when, whether there is an order, and what you can do now. It
prints the next command with the contract and case number filled in, so there is nothing to look up.

**To appeal**, write down why the freeze is wrong, put your own key in `CASEFREEZE_HOLDER_KEY`, and run:

```sh
casefreeze appeal --contract C... --case 1 --appeal appeal.txt
```

- Only the fingerprint goes on the network. **Send the document itself to the reviewer or the issuer**, and keep the
  exact file.
- You have one appeal for each case. Appealing before there is an order can free you sooner, but you cannot add to
  that appeal once an order comes. If no order comes, the freeze runs out anyway.

**When the time has run out**, nothing lifts the freeze by itself, but anyone can. This works when no order came in
time, and when the reviewer did not answer your appeal in time:

```sh
casefreeze release-late --contract C... --case 1 --holder G...
```

Any account's key will do in `CASEFREEZE_HOLDER_KEY`: it only pays the network's fee. If it is too early, the command
says until when, and sends nothing. A freeze under a court order never runs out: only two officers can release it.

`status` exits 0 when no case is open and the holder can send, 1 for anything else and 2 when it could not check, so
a wallet's support desk can use it in a script.

Run on testnet on 27 December 2026 by `scripts/testnet-appeal.sh`. Every `status` was given the token and the holder,
not the contract:

| What was done | Result |
|---|---|
| `status` of a holder who is not frozen | said so |
| `status` after a freeze | named the contract, the case and the next command |
| `appeal` with another holder's key, or twice | refused |
| `appeal` by the holder | the case holds the fingerprint of the document |
| `release-late` before the time had run out, or under a court order | refused, saying until when or why |
| `release-late` by a stranger, on a case that got no order in time | the holder could pay again |
| `release-late` by the holder, whose appeal got no answer in time | the holder could pay again |

## `setup`: one command for the issuer

Putting a token under CaseFreeze takes five transactions from the issuer. `setup` works out which of them are still
needed, shows them, and sends them in order:

| Step | Why |
|---|---|
| Let the issuer freeze holders and take tokens back | two flags on the issuer's account |
| Create the token's asset contract | so a contract can act on the token |
| Upload the rules contract's code | only the first time this code is used |
| Create the rules contract | with your officers, reviewer and time limits |
| Hand the token over | from now on the asset contract takes orders from the rules contract |

Build the [contract](https://github.com/casefreeze/contracts) yourself with `stellar contract build`, put the
issuer's key in `CASEFREEZE_ISSUER_KEY`, and look first:

```sh
casefreeze setup --asset FAIR --officers G...,G... --reviewer G... \
    --wasm casefreeze.wasm --emergency-window 72h --cooldown 168h --notice 24h --answer-time 336h
```

Nothing is sent. It prints the addresses, the times in full and the steps left. Run the same command with `--yes` to
do them. In PowerShell, put quotes around the list of officers.

| Time | Meaning |
|---|---|
| `--emergency-window` | how long a freeze lasts when no order arrives |
| `--cooldown` | how much longer one officer waits to freeze the same holder again |
| `--notice` | how long after an order before tokens can be taken back |
| `--answer-time` | how long the reviewer has to answer, from when there is both an appeal and an order, before anyone can release the holder |

Before you use `--yes`:

- **The reviewer's address and the times cannot be changed** on that contract afterwards. Give the reviewer's account
  [a spare key](#a-spare-key-for-the-reviewer) before you need one. The officers can, see
  [Changing the officers](#changing-the-officers).
- **Giving the token back needs two officers and the reviewer together**, and no open case. The kit has no command for
  it yet; it is the contract's `hand_back`.
- **Holders who already trust the token keep no take-back.** Stellar applies it to trustlines made after the flag is
  set. They can still be frozen.

It checks that what you ask for is allowed and that every officer and reviewer account exists. It reads the new
contract back and compares it with what you asked for **before** handing the token to it. If a run stops halfway, run
the same command again: it carries on from what is on the chain. It will not take a token that another contract or
account already runs.

Run on testnet on 26 December 2026, from new accounts and code the network had not seen:

| What was done | Result |
|---|---|
| `setup` without `--yes` | five steps listed, nothing sent |
| `setup --yes` | flags set, token run by the rules contract, which reads back what was asked for |
| the same command again | nothing sent |
| again with another `--notice` | refused: the token is already run by the first contract |
| a holder added afterwards, then `freeze` | frozen completely, and their tokens can be taken back |
| `setup` for a token whose asset contract was made by hand | only the two missing steps were sent |

## `freeze`: both steps, then a check

Freezing completely takes two signatures from two kinds of key, often held by different people: an officer opens the
case on the contract, and the issuer's key removes the offers the holder had already made.

```sh
casefreeze freeze --contract C... --holder G... --reason reason.pdf
casefreeze freeze --contract C... --holder G... --reason reason.pdf --order order.pdf --court
casefreeze revoke --contract C... --holder G...
```

`casefreeze` is the [released program](#get-it), or `go run ./cmd/casefreeze` from this folder. The documents never leave your machine: only their SHA-256
fingerprints go on chain, so keep the files. An `--order` needs two officers and makes a case that does not run out.

| Key, read from the environment | Needed for |
|---|---|
| `CASEFREEZE_OFFICER_KEY` | `freeze`, `confirm`, `release`, `clawback`, `submit` |
| `CASEFREEZE_SECOND_KEY` | `approve --sign`, and `freeze` with an order, `release` or `clawback` on one computer |
| `CASEFREEZE_REVIEWER_KEY` | `decide` |
| `CASEFREEZE_ISSUER_KEY` | `setup`, `revoke`, and `freeze` or `submit` if you hold it |
| `CASEFREEZE_HOLDER_KEY` | `appeal`, and `release-late`, where any account's key will do |

Keys are never taken on the command line, where shells keep a history, and never printed.

`freeze` sends the second step itself when the issuer's key is there. When it is not, it says the freeze is **not
complete** and gives the `revoke` command for whoever holds that key. It exits 0 when complete, 1 when the case is
open but not complete, and 2 when it failed, with the reason.

Run on testnet on 26 December 2026, with holders who had a sell offer standing before the freeze:

| What was done | Result |
|---|---|
| `freeze` with a key that is not an officer's, or a wrong issuer key | refused, nothing sent |
| `freeze` by one officer, without the issuer key | case opened, "not complete", the old offer still there |
| `freeze` on the same holder again | refused |
| `revoke` with the issuer key | the offer was gone |
| `freeze` with an order, both officers and the issuer key | complete; the case holds the two fingerprints |
| `prepare`, `approve --sign`, `submit`, each step with only that person's keys | complete; the offer was gone |
| `approve` with a different order document | nothing signed |
| `submit` of an already used request, after the holder was released | refused by the network |

What it will not do:

- Send anything if the holder has no trustline, a key is wrong, or the contract would refuse.
- Open a second case on a holder who has one, unless you pass `--another`, and then only one from a court: the
  contract allows no other. Running a command again after a timeout should not freeze someone twice.
- `revoke` a holder who has no open case. That would freeze them outside the rules.
- Sign anything but the exact call it built, or pay more than 200 XLM in fees for one call.

## After the freeze: `confirm`, `release`, `decide`

```sh
# A second officer attaches the order, before the emergency freeze runs out.
casefreeze confirm --contract C... --case 1 --holder G... --reason reason.pdf --order order.pdf

# Two officers let the holder go.
casefreeze release --contract C... --case 1 --holder G...

# The reviewer answers an appeal: --uphold (the freeze was right) or --reject (it was wrong).
casefreeze decide --contract C... --case 1 --holder G... --decision answer.pdf --reject
```

- Each names the holder as well as the case number. If they do not match, nothing is sent, so a mistyped number
  cannot act on someone else.
- `confirm` also needs the second officer's copy of the reason document, and nothing is sent if it is not the one
  recorded.
- Afterwards each looks at the holder again and says how they stand: able to send, still frozen under another case,
  or frozen with old offers still open. It exits 1 when something is left to do.
- Offers that a full revoke removed do not come back when the holder is released.
- A rejected court order stays in force: only two officers can release it.
- `decide --uphold` is refused on a case that has no order yet: there is nothing to judge.
- After the reviewer's time to answer has passed, an appeal can still be accepted but not rejected, and anyone can
  release the holder with [`release-late`](#for-a-holder), unless the order is from a court.
- After a holder wins an appeal, only a court order can freeze them again until the cooldown has passed. `freeze`
  says so if the contract refuses.

Run on testnet on 26 December 2026:

| What was done | Result |
|---|---|
| `confirm` with another holder, another reason document, or the officer who opened the case | refused |
| `confirm` by a second officer | the order was recorded |
| `release` by two officers, after a full revoke had removed the holder's offers | the holder could pay again |
| `prepare-release`, `approve --sign`, `submit`, each step with only that person's keys | the holder could pay again |
| `decide` with no appeal, or with a key that is not the reviewer's | refused |
| `decide --reject` | the case closed and the holder could pay again |
| `decide --reject` on a court order | answer recorded, holder still frozen until two officers released |

## `clawback`: taking tokens back

Two officers can take tokens back from a holder whose case has an order. It cannot be undone, so it shows first:

```sh
casefreeze clawback --contract C... --case 1 --holder G... --amount 25.5
casefreeze clawback --contract C... --case 1 --holder G... --amount 25.5 --yes
```

The first command needs no key and sends nothing. It asks the contract whether this would be allowed now, and shows
what the holder has, how much of it open offers hold, and what was already taken under the case.

The rules are the contract's, and it refuses:

- a case with no order, or one whose notice period is still running (the message says when it ends),
- an appeal with no answer yet, unless the order is from a court,
- more than can be taken. The message says why: the holder has less, open offers hold it until the full revoke, or
  their trustline is older than the issuer's clawback flag.

**A case that has had tokens taken needs `--another` to take more.** So running a command again after a timeout does
not take twice. The case stays open afterwards. The contract does not know what the order says: the two officers have
to match the holder and the amount to it.

Run on testnet on 26 December 2026, on holders with 100 tokens each:

| What was done | Result |
|---|---|
| on a case with no order | refused |
| before the notice period ended | refused, with the time it ends |
| 95 while open offers held 10 | refused: the full revoke is needed first |
| without `--yes`, after the full revoke | what would be taken was shown; the holder still had 100 |
| 25.5 with `--yes` | the holder had 74.5, and the case recorded it |
| the same command again | refused: already taken, `--another` needed |
| 1000 with `--another` | refused: the holder had only 74.5 |
| `prepare-clawback`, `approve` naming another amount | nothing signed |
| `approve` naming the right one, then `submit` | 40 taken |
| the used request again, forced with `--another` | refused by the network |
| while an appeal had no answer | refused; after `decide --uphold`, 10 was taken |

## A holder that is a contract

A smart wallet or a vault is a contract (`C...`), and `--holder` takes one. It has no trustline and no offers: the
token's contract keeps its balance and one flag, so a `freeze` is complete without the issuer's key.

- A frozen contract can neither send **nor receive**.
- **A smart wallet that checks its owner's signature can appeal with it.** A contract with no signer, such as a simple
  vault, can appeal only if its own code makes the call. The `appeal` command signs for accounts only.
- If it holds tokens for many people, they are all frozen together.

Run on testnet on 26 December 2026 by `scripts/testnet-holder.sh`, with the
[test contract](https://github.com/casefreeze/contracts/tree/main/contracts/test-holder), not a passkey smart wallet:

| What was done | Result |
|---|---|
| `freeze` with an order | complete at once; the contract could not send or be paid |
| the contract appeals through its own code | recorded, and `watch` reported it as waiting |
| `decide --uphold`, then `clawback` | 10 tokens taken from the contract |
| `release` | it could send again |

A smart wallet was tried on 27 December 2026, with the
[test wallet](https://github.com/casefreeze/contracts/tree/main/contracts/test-wallet): while frozen it could not send,
its owner's signature filed the appeal, and after `decide --reject` it sent again. That run signed with a one-off
program, not a command of the kit.

## Two officers, two computers

An order needs two officers. If both keys sit on one computer, whoever has that computer is both of them. So each
officer can keep their key on their own machine:

```sh
# First officer. Needs no key.
casefreeze prepare --contract C... --officer G... --second G... --holder G... \
    --reason reason.pdf --order order.pdf --out request.txt

# Second officer, who was sent request.txt and both documents. First look, then sign.
casefreeze approve --contract C... --request request.txt --reason reason.pdf --order order.pdf
casefreeze approve --contract C... --request request.txt --reason reason.pdf --order order.pdf --sign

# First officer, who was sent request.txt back.
casefreeze submit --contract C... --request request.txt
```

```mermaid
sequenceDiagram
    participant One as First officer
    participant Two as Second officer
    participant Chain as Rules contract
    One->>Chain: prepare: would this freeze be allowed?
    One->>Two: request.txt and the two documents
    Two->>Two: approve: read the request, compare the documents, sign
    Two->>One: request.txt, now signed
    One->>Chain: submit
```

- The request holds exactly what gets signed: this contract, this holder, the two fingerprints and the court mark.
  There is no separate description that could say something else. `approve` prints it from the signed part.
- Nothing is signed unless the second officer's own copies of both documents match the fingerprints.
- The signature covers that one freeze. A changed file is refused, it cannot be used twice, and it stops working
  after about a day.
- The files hold no secret key. Anyone who gets one can read which holder is about to be frozen, so send it privately.

The second officer should compare the holder's address with where they know it from, not only with the request.

A release goes the same way. It starts with `prepare-release`, and the second officer names the holder they mean to
release:

```sh
casefreeze prepare-release --contract C... --officer G... --second G... --case 1 --holder G... --out release.txt
casefreeze approve --contract C... --request release.txt --holder G... --sign
casefreeze submit --contract C... --request release.txt
```

So does a clawback. The second officer names both the holder and the amount, from their own reading of the order:

```sh
casefreeze prepare-clawback --contract C... --officer G... --second G... --case 1 --holder G... --amount 25.5 --out take.txt
casefreeze approve --contract C... --request take.txt --holder G... --amount 25.5 --sign
casefreeze submit --contract C... --request take.txt
```

## Changing the officers

An officer leaves, loses a key, or a new one joins. You give the whole new list, so everyone who signs sees who will be
an officer afterwards. Four kinds of people have to agree: the officer who sends it, a second officer, the reviewer and
**everyone who joins**.

```sh
# First officer. Needs no key.
casefreeze prepare-officers --contract C... --officer G... --second G... --officers G...,G...,G... --out change.txt

# The second officer, the reviewer and each new officer, one after another, each on their own computer with only
# their own key set. First look, then sign. --officers is what you were told, not what the file says.
casefreeze approve-officers --contract C... --request change.txt --officers G...,G...,G...
casefreeze approve-officers --contract C... --request change.txt --officers G...,G...,G... --sign

# First officer, who was sent change.txt back with every signature.
casefreeze submit-officers --contract C... --request change.txt
```

- Put your key in `CASEFREEZE_SECOND_KEY`, `CASEFREEZE_REVIEWER_KEY` or `CASEFREEZE_OFFICER_KEY`. Set only one.
- The file goes round **in turn**. If two people sign separate copies, the kit cannot join them.
- Signatures are good for about three days. After that, start again with `prepare-officers`.
- Nothing is signed unless your list matches the file's. Nothing is sent until everyone the contract asks has signed.
- Appoint at least three officers. With two, one lost key stops every release, clawback and further change.
- You need this command: the Stellar CLI cannot sign for a new officer, whose address is inside a list.

Run on testnet on 26 December 2026 by `scripts/testnet-officers.sh`, from new accounts, with one officer leaving and
two joining, and each of the four other signers using only their own key:

| What was done | Result |
|---|---|
| a list with one officer | refused before anything was written |
| `approve-officers` naming other officers, and `submit-officers` before all had signed | nothing changed |
| a key the change does not ask | refused |
| four signatures, then `submit-officers` | the contract listed the three new officers |
| the same file again | refused by the contract |
| `freeze` by the officer who left | refused |
| `freeze` by an officer who joined | case opened |

## A spare key for the reviewer

The contract names the reviewer by account address, for good. A Stellar account can have more than one key, so the
reviewer can lose one, or hand the job to someone else, without the address changing. **The spare has to be added while
a working key still exists.** With the [Stellar CLI](https://developers.stellar.org/docs/tools/cli), where `reviewer`
is the reviewer's own identity and `G...` the spare's public key:

```sh
stellar tx new set-options --source reviewer --signer G... --signer-weight 1
```

Put the spare's secret key in `CASEFREEZE_REVIEWER_KEY` and `decide` and `approve-officers` work with it. No new flag:
the kit reads from the chain which keys count for the reviewer's account. `setup` says when there is only one.

- **A spare is as powerful as the first key.** Whoever holds it can answer appeals, and can remove the first key.
- **Never add an officer's or the issuer's key.** The reviewer would no longer be independent. The contract compares
  addresses and cannot see this; `setup` refuses it and the kit will not sign with an officer's key, but other tools
  do not check, and neither does the public record.
- To switch the first key off, set its weight to 0 (`--master-weight 0`), **only after** you have seen the spare work.
  A mistake here can lock the account for good.
- The kit signs with one key. An account that needs two together cannot be used with it.

Run on testnet on 26 December 2026 by `scripts/testnet-reviewer.sh`:

| What was done | Result |
|---|---|
| `setup` with a reviewer who has one key | it said so |
| `setup`, and `decide`, with an officer's key listed on the reviewer's account | refused |
| spare added, first key switched off, then `decide` with the first key or a stranger's | refused |
| `decide` with the spare | appeal answered, the holder could send again |
| change of officers, the reviewer signing with the spare | the contract listed the new officers |

## `watch`: what needs a person

It reads every case on testnet and lists the open ones that need somebody. It only reads, so it needs no key.

```sh
go run ./cmd/casefreeze watch --contract <rules contract address>
```

Output from a testnet run on 26 December 2026 (holder addresses shortened here, in the wording used now):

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
      No order arrived in time. The holder stays frozen until someone releases them, which anyone
      can do (casefreeze release-late).
```

| Exit code | Meaning |
|---|---|
| 0 | nothing needs attention |
| 1 | something does |
| 2 | it could not check |

An appeal whose time has passed is listed as `answer overdue`.

A read that fails is never treated as "all fine": the whole check fails with exit 2. That makes it safe to run on a
schedule and alert on anything but 0. `watch` does not schedule itself.

## How it works

```mermaid
flowchart LR
    W[watch] --> C[chain]
    S[setup] -->|the issuer's key| C
    H[status, appeal, release-late] --> C
    F[freeze, revoke, confirm, release, decide, clawback, two-computer commands] --> C
    C -->|signed calls| R
    C -->|full revoke| L
    C -->|simulated calls| R[rules contract]
    C -->|simulated calls| T[asset contract]
    C -->|ledger entries| L[holder trustlines]
```

```text
cmd/casefreeze/   the command line: flags and printing
chain/            reads and changes the contract and trustlines through Stellar RPC
setup/            what a new deployment still needs, and doing it in order
account/          the flags of a Stellar account that matter here
freeze/           the order of a complete freeze, and what to say when half of it fails
casework/         confirm, release, decide and clawback: the checks before, and a look after. Also what a
                  holder can see and do
history/          what was done to the token, whoever did it, from the network's event log
watch/            the warning rules, and the scan over every case
contract/         the case rules contract: data and calls
trustline/        how far a holder can still use the token
internal/fakerpc/ a stand-in RPC server for tests
```

## Checking it

All the testnet checks named here were run again against the current contract on 27 December 2026.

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

To check `setup` against testnet from nothing, and the commands against a deployment with offers that have to
disappear:

```sh
scripts/testnet-setup.sh path/to/casefreeze.wasm path/to/casefreeze-binary
scripts/testnet-freeze.sh path/to/casefreeze.wasm path/to/casefreeze-binary
scripts/testnet-cases.sh path/to/casefreeze.wasm path/to/casefreeze-binary
scripts/testnet-appeal.sh path/to/casefreeze.wasm path/to/casefreeze-binary
scripts/testnet-clawback.sh path/to/casefreeze.wasm path/to/casefreeze-binary
```

## Limits

- `watch` reads every case ever opened, one at a time. This will be slow with many cases. `status` reads back from the
  newest until it has all of the holder's open cases.
- Reading a case whose storage has been archived is not tested.
- `setup` uploads whatever contract file you give it. Build it yourself from the source.
- A holder that is a contract is tested against the stand-in server only, not on testnet.
- It needs a contract that has the `config` call. Older testnet deployments do not.
- Keys sit in environment variables. There is no hardware wallet or multisignature support.
- Between the two steps of a freeze there are a few seconds in which an old offer can still be taken.

## Still to build

A command to hand the token back.
Plan: [ROADMAP.md](ROADMAP.md).
