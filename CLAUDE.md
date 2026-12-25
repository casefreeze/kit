# Working rules

Read `AGENTS.md` first.

- Every change updates `ROADMAP.md`, or the commit message has a line `Roadmap: none - <reason>`.
- Testnet only. No publish without the owner's yes.
- No secret keys in code, tests or logs. Signing is passed in by the caller.
- The contract is the source of truth: data shapes here follow `types.rs`.
- Do not depend on Horizon.
