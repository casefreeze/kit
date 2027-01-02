# Roadmap: kit

`[x]` done and checked, `[~]` partly, `[ ]` not started. **Update this file with every change.**

- [x] 2.0 Folders and data shapes, in Go (moved from TypeScript on 25 December 2026)
- [x] 2.1 Issuer setup in one command: `setup`, which shows the steps first (26 December 2026)
- [x] 2.2 Complete freeze (`freeze`, `revoke`) with a check after (26 December 2026)
- [x] 2.3 `confirm`, `release` and `decide` (26 December 2026)
- [x] 2.4 `status`: how a holder stands, in plain words, from their address and token alone (27 December 2026)
- [x] 2.5 `watch` reads every case on testnet and says which need a person (26 December 2026)
- [x] 2.6 Release builds of the command line: v0.1.0, a test release for five kinds of computer (27 December 2026)
- [~] 2.7 Test `watch` on an archived case and on a holder that is a contract: a contract holder ran on testnet (26
      December 2026). No case can be archived yet, as each is kept for 90 days
- [x] 2.8 Two officers on two computers: `prepare`, `approve`, `submit` (26 December 2026)
- [x] 2.9 `appeal`: a holder files their appeal with their own key (27 December 2026)
- [x] 2.10 `clawback`: built on 26 December 2026 and **taken out on 27 December 2026**. CaseFreeze is about freezing
      fairly; taking tokens is a larger power that the rules do not need
- [x] 2.11 Changing the officers: built on 26 December 2026 and **taken out on 27 December 2026**. Handing the token
      back and setting up a new contract does the same, with less to trust
- [x] 2.12 A spare key on the reviewer's account works for `decide`, and `setup` says when there is none (26 December
      2026)
- [x] 2.13 The reviewer's time to answer: `setup --answer-time`, and `watch` says when it has passed (27 December 2026)
- [x] 2.14 Reads what was done to the token, whoever did it, from the network's event log, for the public record
      (27 December 2026). It now reads every page of the log, and stops on a server that shows no events of ordinary
      transactions (28 December 2026)
- [x] 2.15 `release-late`: anyone lifts a freeze that got no order in time, or whose appeal got no answer in time
      (27 December 2026)
- [x] 2.16 `prepare-hand-back`: two officers and the reviewer give the token back to its issuer, each on their own
      computer. With `setup` it is how officers are changed (27 December 2026)
- [x] 2.17 A deleted trustline under an open case is no longer counted as a complete freeze: `watch` reports it,
      `revoke` says so, and so do `confirm`, `release` and `decide` (28 December 2026)
- [x] 2.18 A holder can appeal from a browser wallet: the kit hands out the unsigned appeal and sends it only if what
      comes back is that same transaction, signed. A wallet can also accept a token, and send the release of a case whose time has run out (31 December 2026)
- [x] 2.19 The full revoke of an empty trustline also leaves 0.0000001 of the token on it, so the holder cannot delete
      the line and the freeze with it. A freeze that leaves the line empty is not counted as complete (unit tests and
      testnet, 1 January 2027)
- [x] 2.20 Say that a freeze without the second step leaves tokens in a liquidity pool for sale, and check on testnet
      that the second step takes the holder out of the pool: `scripts/testnet-pool.sh` (1 January 2027)
- [x] 2.21 Closing one of several cases no longer says the holder stays frozen when they can send, or when the second
      step is missing (unit tests, 1 January 2027)
- [x] 2.22 A second step that may have gone through is reported as "not confirmed", not as missing (unit tests,
      1 January 2027)
- [x] 2.23 Closing the last case says that a stop the issuer made for another reason is undone too, and has to be made
      again (unit tests, 2 January 2027)
- [x] 2.24 `hold` and `release-held`, for a stop the issuer made for its own reason: closing the last case then leaves
      the holder stopped for the emergency window, and `status`, `watch` and the closing message say so (contract 4.13;
      unit tests and testnet, 2 January 2027)

## Next

Planned, not started. Details are in the
[planned issues](https://github.com/casefreeze/contracts/blob/main/docs/ISSUE_PLAN.md).

- [ ] `refreeze`: apply an open case again without the Stellar CLI
- [ ] `verify`: check a document against the fingerprint in a case
- [ ] `config`: who the officers and reviewer are, and the time limits
- [ ] `watch`: say when a frozen holder's trustline is empty and can be deleted
