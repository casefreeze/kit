# CaseFreeze kit

A TypeScript library and command line for issuers, holders and wallet support. **Only the shapes exist so far.**

## The problem

Freezing someone properly on Stellar takes more than one step. A freeze through the asset contract leaves the
holder's sell offers open, so the issuer must also send a full revoke. A wallet showing a failed payment cannot say
why. Without a tool, each issuer has to work this out alone.

## What it will do

- Freeze completely (both steps) and check the result.
- Confirm, release, appeal and decide.
- Tell a holder's status in plain words.

The case rules are in [contracts](https://github.com/casefreeze/contracts). Plan: [ROADMAP.md](ROADMAP.md).
