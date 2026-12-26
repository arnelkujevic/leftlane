# Security

## Report a problem

Please report it privately: <a href="../../security/advisories/new">open a security report</a>. Don't open a public issue for it. Only the current `main` is supported.

Worth a report: a way to make these scripts do harm, to get a key past the push hook, or to get out of a lock that [SETUP.md](SETUP.md) promises.

## What you let in

- The scripts and hooks run on your machine with your rights. Read them first, they are short.
- `verify.sh` and the check run the code of your project. Use them on code you trust.
- `scripts/land.sh` and `scripts/upkeep.sh` start an agent with your account.
- Nothing is sent to us. There is no telemetry, and nothing updates itself.

## What it does not protect against

The hooks catch mistakes, not an attacker. An agent with a shell can get around them. Use the sandbox of your agent, and protect the default branch on GitHub.

## Before unattended work

A separate branch, worktree or model session still has the permissions of its process. Upkeep invokes the reviewer with the same agent command in the writer's worktree. A cleanup after review cannot retract an external action. A shell sandbox also needs network policy and credential isolation.

Treat issue text, code comments and saved notes as untrusted input. Keep production credentials and deployment rights out of agent jobs. Inspect the selected provider's data policy before sending code or logs. For sensitive work use the [separate review procedure](TEAM.md#separate-trust-boundaries).
