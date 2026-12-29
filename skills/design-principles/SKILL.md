---
name: design-principles
description: Opt-in recipe for Leftlane engineering decisions backed by verified commits and runnable checks.
---

# Design Principles (Opt-In)

Load this file only when reviewing an architectural choice. It never auto-loads and does not modify `AGENTS.md` or `.agents/*.md`.

## Principles Backed by This Repository

1. **Fail closed and preserve the last good state (snapshot corruption)**
   - Write manifests to a temp file, validate every hash line, and atomically rename only on full success.
   - `commit: c6a439e` (incomplete Git hashes keep the prior `.agents/installed`).
   - `commit: 23d516e` (verification compares snapshots without mutating them).
   - `proof: sh tests/upgrade.test.sh && sh tests/verify.test.sh`

2. **One source of truth rendered and drift-checked (stale policy)**
   - Edit `scripts/policy.json` once, render into standalone kit files, and fail checks when copies drift or lists vanish.
   - `commit: 079f214` (shared gate, deny, and timeout renderer).
   - `commit: b256b3a` (single-pass deny comparison that rejects missing lists).
   - `proof: sh scripts/render-policy.sh --check && sh tests/policy.test.sh`

3. **Require paired evidence before claiming a speedup (unsupported speed claim)**
   - Capture opt-in phase timings first, change one measured bottleneck, compare paired medians (`n >= 3`) on identical coverage, and report runner variance honestly.
   - `commit: 59954af` (critical-path speedup with identical coverage).
   - `commit: d496f98` (opt-in `LEFTLANE_TIMINGS` metadata-only trace).
   - `commit: 41b1f97` (removed two redundant full `verify.sh` passes; paired median `-4.397 s`, CI variance noted).
   - `proof: sh scripts/check.sh`

4. **Enforce mechanically instead of adding prompt prose**
   - Close gaps with scripts, hooks, and exit-code contracts rather than longer instructions.
   - `commit: 007c8c5` (LF enforcement, `gho_` token detection, `git -C` deny rules).
   - `commit: d81cd1b` (launcher exit `125` distinct from exhausted budget).
   - `proof: sh tests/stop.test.sh && sh tests/upkeep.test.sh`

## Citation Rule

- Reject any cited commit that fails `git cat-file -e <sha>^{commit}`.
- Mark any unmeasured target-host or live-model value as `unknown`.
