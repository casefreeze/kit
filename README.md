# CaseFreeze kit

A command line and watcher, written in Go, for issuers and holders. **No command works yet.** What exists: the data
shapes and the rules for what a watcher should warn about.

## The problem

Freezing someone properly on Stellar takes more than one step. A freeze through the asset contract leaves the
holder's sell offers open, so the issuer must also send a full revoke. And very little happens by itself: an expired
freeze stays until somebody lifts it, and an issuer going around its own rules goes unnoticed unless someone looks.

## What it will do

- Freeze completely (both steps) and check the result.
- Confirm, release, take back, appeal and decide.
- Watch open cases and warn about what needs a person.
- Tell a holder's status in plain words.

## Layout

```text
cmd/casefreeze/   the command line
contract/         the case rules contract: data and calls
trustline/        how far a holder can still use the token
watch/            what needs attention
```

The case rules are in [contracts](https://github.com/casefreeze/contracts). Plan: [ROADMAP.md](ROADMAP.md).
