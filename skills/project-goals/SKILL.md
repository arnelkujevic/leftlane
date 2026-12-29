---
name: project-goals
description: Opt-in table of Leftlane subsystems, reproducible metrics, baselines, and failure thresholds.
---

# Project Goals (Opt-In)

Load this file only when checking subsystem health or proposing a change. Missing live measurements stay `unknown`; never estimate or extrapolate them.

| Subsystem | Metric | Baseline | Failure Threshold | Proof Command |
| --- | --- | --- | --- | --- |
| Snapshot (`snapshot.sh`) | Byte parity, atomic rollback on hash failure, Git call count | 1 batch on full install, 0 on empty; preserves prior list on fail/short/invalid/extra | Any corrupted/partial list, leftover `installed.*`, or >1 batch | `sh tests/upgrade.test.sh` |
| Policy (`scripts/policy.json`) | Drift files across kit copies; timeout ordering | 0 drift files; `suite < stop < hook` | Any stale file, missing deny list, or invalid timeout accepted | `sh scripts/render-policy.sh --check && sh tests/policy.test.sh` |
| Verification gate (`scripts/check.sh`) | Suite pass count, per-suite limit, opt-in trace | `638 ok` local (`d496f98`), `wall_s=83.319`, `overlap=5.21x`, limit `240 s` | Any red/empty/timed-out suite passing, or trace leaking env/paths | `sh scripts/check.sh` |
| Stop/push/limit (`scripts/stop.sh`, `scripts/limit`) | Hook JSON contract, 3-strike breaker, process-group kill | `86 ok` (`d496f98`); `exit 124` kills grandchild | Hanging child survives, secret passes pre-push, or bad JSON | `sh tests/stop.test.sh` |
| Upkeep/context (`scripts/upkeep.sh`, `tests/context.test.sh`) | Default prompt bytes, duplicate bytes, review isolation | `AGENTS.md` `345 B`, `.agents/ticket.md` `853 B`, `.agents/review.md` `938 B`, 0 duplicate bytes | Prompt growth without decision, duplicate text, or unverified `review.md` | `sh tests/context.test.sh && sh tests/replay.test.sh && sh tests/upkeep.test.sh` |
| Live model pass rate / token usage | End-to-end unseen task | `unknown` (no live model trials in offline gate) | Claiming a winner without blinded controlled evidence | `unknown` |
| Real reviewer host sandbox | Non-fake isolation probe on target host | `unknown` (requires operator host) | Treating fake runner as live sandbox proof | `unknown` |

## Linked Evidence

- Snapshot corruption: `commit: c6a439e`
- Stale policy: `commit: 079f214`
- Unsupported speed claim (requires paired runs + trace): `commit: d496f98`, `commit: 41b1f97`
- Always verify every `commit: <sha>` with `git cat-file -e <sha>^{commit}` and keep unmeasured numbers `unknown`.
