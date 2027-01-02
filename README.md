<p align="center"><img src="https://raw.githubusercontent.com/casefreeze/.github/main/profile/logo.svg" alt="CaseFreeze logo" width="128"></p>

# CaseFreeze kit: the Stellar command line for fair token freezes

[![Built for Stellar](https://img.shields.io/badge/built%20for-Stellar-000000?logo=stellar&logoColor=white)](https://stellar.org)
[![Soroban](https://img.shields.io/badge/smart%20contract-Soroban-7B61FF)](https://developers.stellar.org/docs/build/smart-contracts/overview)
![Go](https://img.shields.io/badge/written%20in-Go-00ADD8)
[![CI](https://github.com/casefreeze/kit/actions/workflows/ci.yml/badge.svg)](https://github.com/casefreeze/kit/actions/workflows/ci.yml)
[![Documentation](https://img.shields.io/badge/read-documentation-blue)](https://github.com/casefreeze/contracts/blob/main/docs/README.md)
[![Try it](https://img.shields.io/badge/try%20it-in%20your%20browser-brightgreen)](https://casefreeze.github.io/record/try/)

**Documentation:** [All documents](https://github.com/casefreeze/contracts/blob/main/docs/README.md) · [What a freeze does](https://github.com/casefreeze/contracts/blob/main/docs/FREEZES.md) · [Architecture](https://github.com/casefreeze/contracts/blob/main/docs/ARCHITECTURE.md) ·
[Limitations](https://github.com/casefreeze/contracts/blob/main/docs/LIMITATIONS.md) · [Roadmap](ROADMAP.md) · [Contributing](CONTRIBUTING.md)

**Built for Stellar.** The Go command line for [CaseFreeze](https://github.com/casefreeze/contracts): Stellar token
issuers and holders use it to set up, freeze, appeal and release through a Soroban contract. Testnet only. Not audited.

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

## Why this exists

A Stellar token issuer can freeze a holder's money with one signed transaction, with no reason, end or appeal.
[CaseFreeze](https://github.com/casefreeze/contracts) makes a freeze a case, and this is how people act on one.

A contract only enforces rules, and very little happens by itself. A freeze through Stellar's
asset contract leaves the holder's sell offers open until the issuer also sends a full revoke. An unconfirmed freeze
stays until somebody lifts it. A holder with an empty trustline can delete it, and the freeze with it. An appeal waits
until the reviewer answers. An issuer using its own key to go around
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

A program can let a holder appeal **from their own wallet**, so that their secret key stays where it is:
`client.Wallet(address, sign).Appeal(...)` hands `sign` the unsigned transaction and sends it only if what comes back is
that same transaction, signed.
The release below works the same way, with `ReleaseExpired` and `ReleaseUnanswered`.

**When the time has run out**, nothing lifts the freeze by itself, but anyone can. This works when no order came in
time, and when the reviewer did not answer your appeal in time:

```sh
casefreeze release-late --contract C... --case 1 --holder G...
```

Any account's key will do in `CASEFREEZE_HOLDER_KEY`: it only pays the network's fee. If it is too early, the command
says until when, and sends nothing. A freeze under a court order never runs out: only two officers can release it.

**A hold of the issuer's.** The issuer can say it has also stopped an account for a reason of its own
([`hold`](#the-issuers-own-stop-hold-and-release-held)). The account then stays stopped for a short, set time after
its last case closes. `status` says until when, and after that anyone can lift it:

```sh
casefreeze release-held --contract C... --holder G...
```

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
| Let the issuer freeze holders | one flag on the issuer's account. Its other flags are left as they are |
| Create the token's asset contract | so a contract can act on the token |
| Upload the rules contract's code | only the first time this code is used |
| Create the rules contract | with your officers, reviewer and time limits |
| Hand the token over | from now on the asset contract takes orders from the rules contract |

Build the [contract](https://github.com/casefreeze/contracts) yourself with `stellar contract build`, put the
issuer's key in `CASEFREEZE_ISSUER_KEY`, and look first:

```sh
casefreeze setup --asset FAIR --officers G...,G...,G... --reviewer G... \
    --wasm casefreeze.wasm --emergency-window 72h --cooldown 168h --answer-time 336h
```

Nothing is sent. It prints the addresses, the times in full and the steps left. Run the same command with `--yes` to
do them. In PowerShell, put quotes around the list of officers.

| Time | Meaning |
|---|---|
| `--emergency-window` | how long a freeze lasts when no order arrives |
| `--cooldown` | how much longer one officer waits to freeze the same holder again |
| `--answer-time` | how long the reviewer has to answer, from when there is both an appeal and an order, before anyone can release the holder |

Before you use `--yes`:

- **The officers, the reviewer's address and the times cannot be changed** on that contract afterwards. See
  [Changing the officers](#changing-the-officers). Give the reviewer's account
  [a spare key](#a-spare-key-for-the-reviewer) before you need one.
- **Name at least three officers.** With two, one lost key means no order can be attached, a court-ordered freeze can
  never be lifted, and the token can never be handed back. `setup` warns when you name only two.
- **Giving the token back needs two officers and the reviewer together**, and no open case. See
  [Giving the token back](#giving-the-token-back).
- **There is no command for taking a holder's tokens**, and the contract has no such call. An issuer that has
  switched clawback on for its own account can still do it with its own key. `setup` does not switch it on, and the
  [public record](https://github.com/casefreeze/record) lists it, if a reading is made while the network's log still
  holds it.

It checks that what you ask for is allowed and that every officer and reviewer account exists. It reads the new
contract back and compares it with what you asked for **before** handing the token to it. If a run stops halfway, run
the same command again: it carries on from what is on the chain. It will not take a token that another contract or
account already runs.

Run on testnet on 27 December 2026, from new accounts and code the network had not seen:

| What was done | Result |
|---|---|
| `setup` without `--yes` | five steps listed, nothing sent |
| `setup --yes` | the freeze flag set and the clawback flag not, token run by the rules contract, which reads back what was asked for |
| the same command again | nothing sent |
| again with another `--cooldown` | refused: the token is already run by the first contract |
| a holder added afterwards, then `freeze` | frozen completely |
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
| `CASEFREEZE_OFFICER_KEY` | `freeze`, `confirm`, `release`, `submit` |
| `CASEFREEZE_SECOND_KEY` | `approve --sign`, and `freeze` with an order or `release` on one computer |
| `CASEFREEZE_REVIEWER_KEY` | `decide`, and `approve --sign` when the token is given back |
| `CASEFREEZE_ISSUER_KEY` | `setup`, `revoke`, `hold`, and `freeze` or `submit` if you hold it |
| `CASEFREEZE_HOLDER_KEY` | `appeal`; and `release-late` and `release-held`, where any account's key will do |

Keys are never taken on the command line, where shells keep a history, and never printed.

`freeze` sends the second step itself when the issuer's key is there. When it is not, it says the freeze is **not
complete** and gives the `revoke` command for whoever holds that key. It exits 0 when complete, 1 when the case is
open but not complete, and 2 when it failed, with the reason. When it cannot tell whether the second step went through,
it says **not confirmed** and does not guess.

### An empty trustline

A holder may delete an empty trustline, and the freeze goes with it. They can then add it back and use tokens they had
put somewhere else before the freeze. So when the line holds nothing, the second step also pays **0.0000001 of the
token** onto it, in the same transaction that revokes it. The network then refuses to delete the line.

- The issuer's key makes the payment, so it creates 0.0000001 of the token, and the holder keeps it after a release.
- It is only as good as the second step. Between the case and that step the holder can still delete the line, and a
  line deleted before the freeze cannot be frozen at all.
- If the network does not take the payment, the holder is still revoked and the command says **not complete**.
- `watch` does not yet say that a frozen holder's line is empty.
- It is in the program built from this folder. The released v0.1.0 does not do it.

Run on testnet on 1 January 2027 by `scripts/testnet-empty-line.sh`, with a holder who had put their 100 tokens in a
claimable balance and then filled their small line with an offer to buy:

| What was done | Result |
|---|---|
| `freeze` with the issuer key | the offer gone, 0.0000001 on the line, complete |
| the holder deletes the line, alone or to add it back, claim and pay in one transaction | refused by the network |
| `freeze` without the issuer key, on a second holder | not complete, and says the line can be deleted |
| `revoke` for that holder | 0.0000001 on the line, the same escape refused |
| two officers release the first holder, who claims the parked tokens | worked |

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

### Tokens in a liquidity pool

Until the second step is sent, tokens the holder put in a liquidity pool can still be bought from it, and the holder
can take their share out. The second step takes them out of the pool and leaves their tokens waiting where they cannot
claim them while the case stands. Run on testnet on 1 January 2027 by `scripts/testnet-pool.sh`:
[what happened](https://github.com/casefreeze/contracts/blob/main/docs/LIQUIDITY_POOLS.md).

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
  frozen with old offers still open, with an [empty trustline](#an-empty-trustline) they could delete, or with the
  trustline deleted. It exits 1 when something is left to do.
- Offers that a full revoke removed do not come back when the holder is released.
- Closing the last case authorizes the account, even if the issuer had also stopped it with its own key for another
  reason. The command says so, and the issuer has to stop it again. A [hold](#the-issuers-own-stop-hold-and-release-held)
  recorded before the close avoids that.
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

### The issuer's own stop: `hold` and `release-held`

The issuer may stop an account with its own key for a reason that has nothing to do with the case. The token cannot
tell the two apart, so closing the case would undo both. While a case is open, the issuer can record the other one:

```sh
casefreeze hold --contract C... --holder G... --reason other-reason.pdf
```

- It is signed with the issuer's key, and only the fingerprint of the document goes on the network.
- When the holder's last case closes, the account stays stopped for as long as an emergency freeze lasts. The closing
  command says so, with the date.
- After that, anyone can lift it with `release-held`, and `watch` says that a hold is waiting to be lifted.
- To stop the account for longer, open a case. A hold has no appeal, which is why it is short.
- It needs a contract deployed from 2 January 2027 or later, and both commands are newer than v0.1.0, so
  [build the newest code](#get-it). An older contract has no holds, and `status` shows none.

Run on testnet on 2 January 2027 by `scripts/testnet-hold.sh`: after two officers released the case the holder still
could not send, lifting the hold early was refused, and once the time had passed a stranger lifted it and the holder
could send.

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
| `decide --uphold` | it stayed frozen |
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

## Giving the token back

Two officers and the reviewer can end the contract's power over the token and give it back to its issuer. The request
goes round like a freeze does, to one person more:

```sh
# First officer. Needs no key. Every case has to be closed.
casefreeze prepare-hand-back --contract C... --officer G... --second G... --out back.txt

# The second officer, then the reviewer, or the other way round. Each uses only their own key.
casefreeze approve --contract C... --request back.txt --asset CODE:ISSUER
casefreeze approve --contract C... --request back.txt --asset CODE:ISSUER --sign

# First officer, once both have signed.
casefreeze submit --contract C... --request back.txt
```

- **It goes to the token's own issuer and nowhere else.** A wrong address could never be undone, so the kit has no
  option for another and will not sign for one. A contract built from the source since 1 January 2027 refuses one too;
  a contract deployed before then takes any address.
- It is refused when nobody can sign for the issuer's account: the token would be out of everyone's reach for good.
  An issuer that locks its account can therefore never change its officers.
- Each signature is good for about three days. The reviewer can use [a spare key](#a-spare-key-for-the-reviewer).
- **From then on the issuer alone decides who is frozen**, with no case and no appeal, until it runs `setup` again.
- An officer who goes on using the old contract is told that it does not run the token any more.

## Changing the officers

The officers are fixed for the life of a contract. To change them, move the token to a new contract:

1. Close the open cases.
2. [Give the token back](#giving-the-token-back).
3. The issuer runs `setup` with the new officers. That makes a new contract, with a new address to tell everyone.

The old cases stay readable in the old contract. A holder who won an appeal there is not protected in the new one, and
between steps 2 and 3 there are no rules at all, so do them close together.

Run on testnet on 27 December 2026 by `scripts/testnet-handback.sh`, each step with only that person's keys:

| What was done | Result |
|---|---|
| `prepare-hand-back` while a case was open | refused, nothing written |
| `approve` naming another token, or signing for the reviewer with an officer's key | nothing signed |
| `submit` before the reviewer had signed | refused |
| `submit` after both had signed, the reviewer with a spare key | the token took its orders from the issuer |
| `freeze` on the old contract, or sending the same request again | refused |
| `setup` with one officer replaced | a new contract; the new officer froze a holder, the one who left could not |
| `status` with only the token and the holder | found the new contract |
| reading the old case | still there |

## A spare key for the reviewer

The contract names the reviewer by account address, for good. A Stellar account can have more than one key, so the
reviewer can lose one, or hand the job to someone else, without the address changing. **The spare has to be added while
a working key still exists.** With the [Stellar CLI](https://developers.stellar.org/docs/tools/cli), where `reviewer`
is the reviewer's own identity and `G...` the spare's public key:

```sh
stellar tx new set-options --source reviewer --signer G... --signer-weight 1
```

Put the spare's secret key in `CASEFREEZE_REVIEWER_KEY` and `decide` works with it. No new flag:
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

## `watch`: what needs a person

It reads every case of the contract you name and lists the open ones that need somebody. It only reads, so it needs no key.

```sh
go run ./cmd/casefreeze watch --contract <rules contract address>
```

Output on 28 December 2026 for the seven cases `scripts/testnet-watch.sh` made on testnet the day before (holder
addresses shortened here). The line under "incomplete" now names liquidity pools too:

```text
cases: 7, open: 6, needing attention: 5

case 2  holder GB7N…5JL6
  incomplete
      The holder cannot send, but any offers they made earlier can still be taken.
      The issuer's key has to send a full revoke (casefreeze revoke).

case 3  holder GCMS…KPTH
  can send
      The case is open, but the holder's trustline is authorized, so the holder can send.
      If the case still stands, an officer can apply it again with the contract's refreeze,
      which the kit has no command for: its README shows the call.

case 4  holder GAEH…OC74
  answer overdue
      The reviewer did not answer in time. Anyone can now release the holder
      (casefreeze release-late).

case 5  holder GDJM…YX5Q
  expired
      No order arrived in time. The holder stays frozen until someone releases them, which anyone
      can do (casefreeze release-late).

case 7  holder GDWS…HES4
  no trustline
      The case is open, but the holder has deleted the trustline. If they add it again, the new one
      may not be frozen.
```

| Exit code | Meaning |
|---|---|
| 0 | nothing needs attention |
| 1 | something does |
| 2 | it could not check |

An appeal whose time has passed is listed as `answer overdue`.

A read that fails is never treated as "all fine": the whole check fails with exit 2. That makes it safe to run on a
schedule and alert on anything but 0. It reads how each holder stands at that moment, not where tokens have gone.
`watch` does not schedule itself.

**Applying a freeze again.** `refreeze` is a call on the contract that the kit has no command for. An officer sends it
with the [Stellar CLI](https://developers.stellar.org/docs/tools/cli), where `officer` is their own identity and `G...`
its address:

```sh
stellar contract invoke --id C... --source officer --network testnet --send=yes -- refreeze --officer G... --case_id 1
```

It stops payments as a freeze does, so the issuer's `casefreeze revoke` is needed after it to remove offers. It fails
while the holder has no trustline, and on a case whose time has run out.

## How it works

```mermaid
flowchart LR
    W[watch] --> C[chain]
    S[setup] -->|the issuer's key| C
    H[status, appeal, release-late] --> C
    F[freeze, revoke, confirm, release, decide, two-computer commands] --> C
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
casework/         confirm, release and decide: the checks before, and a look after. Also what a holder can
                  see and do
history/          what was done to the token, whoever did it, from the network's event log
watch/            the warning rules, and the scan over every case
contract/         the case rules contract: data and calls
trustline/        how far a holder can still use the token
internal/fakerpc/ a stand-in RPC server for tests
```

## Checking it

All the testnet checks named here were run again against the current contract on 1 January 2027.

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
scripts/testnet-empty-line.sh path/to/casefreeze.wasm path/to/casefreeze-binary
scripts/testnet-cases.sh path/to/casefreeze.wasm path/to/casefreeze-binary
scripts/testnet-appeal.sh path/to/casefreeze.wasm path/to/casefreeze-binary
scripts/testnet-handback.sh path/to/casefreeze.wasm path/to/casefreeze-binary
scripts/testnet-hold.sh path/to/casefreeze.wasm path/to/casefreeze-binary
scripts/testnet-pool.sh path/to/casefreeze.wasm path/to/casefreeze-binary     # needs Go too
```

## Limits

- "Frozen completely" is about the account's own line for the token. Tokens the holder put elsewhere before the freeze,
  such as a claimable balance that names a second person, are not reached
  ([what is not guaranteed](https://github.com/casefreeze/contracts/blob/main/docs/GUARANTEES.md)).
- Closing the last case authorizes the account again, even if the issuer stopped it with its own key for a separate
  reason while the case was open. The contract cannot tell the two apart, so the issuer has to record a
  [hold](#the-issuers-own-stop-hold-and-release-held) before the close, or stop the account again after it.
- `watch` reads every case ever opened, one at a time. This will be slow with many cases. `status` reads back from the
  newest until it has all of the holder's open cases.
- A case is stored for 90 days from its last change, and there is no command to renew one. The kit passes on the
  instruction to restore an archived case, tested against a stand-in server; it has not been run against a case
  really archived on a network.
- `setup` uploads whatever contract file you give it. Build it yourself from the source.
- It needs a contract that has the `config` call. Older testnet deployments do not.
- Keys sit in environment variables. There is no hardware wallet or multisignature support.
- Between the two steps of a freeze there are a few seconds in which an old offer can still be taken, and pooled
  tokens bought.

## Plan

[ROADMAP.md](ROADMAP.md).
