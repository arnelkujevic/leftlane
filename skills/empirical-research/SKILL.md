---
name: empirical-research
description: Opt-in checklist for the smallest falsifiable offline experiment before changing architecture.
---

# Empirical Research (Opt-In)

Prefer existing tests and small disposable experiments over new prose or speculative rewrites.

## Checklist

1. State one falsifiable hypothesis and change one variable at a time.
2. Run inside a disposable copy or temp directory with zero remote writes or live model calls.
3. Reproduce the failing case first (red before green).
4. For any speed claim, capture an opt-in trace (`LEFTLANE_TIMINGS`), run paired idle `AB/BA/AB` medians (`n >= 3`), and check runner-class variance separately.
5. Verify every cited commit via `git cat-file -e <sha>^{commit}`; reject invented citations.
6. Record missing measurements explicitly as `unknown`.

## Worked Examples

### 1. Snapshot corruption
- Hypothesis: a failed or truncated `git hash-object` call must not overwrite `.agents/installed`.
- Proof: inject `fail`, `short`, `invalid`, and `extra` via a fake `git` in `tests/upgrade.test.sh` and compare before/after bytes.
- `commit: c6a439e`
- `proof: sh tests/upgrade.test.sh`

### 2. Stale policy
- Hypothesis: removing a deny rule or shifting a timeout in one copy must be caught automatically without relying on parity between two stale files.
- Proof: mutate individual copies in a throwaway directory and confirm `render-policy.sh --check` names every drifted file.
- `commit: 079f214`
- `proof: sh tests/policy.test.sh`

### 3. Unsupported speed claim
- Hypothesis: eliminating two redundant full `verify.sh` passes reduces `tests/verify.test.sh` wall time without losing assertions.
- Proof: inspect `LEFTLANE_TIMINGS` first (`d496f98`), run `n = 3` paired `AB/BA/AB` idle runs comparing `f698c80` vs candidate (`41b1f97`), require equal `135 ok` coverage, and report single-run CI variance (`unknown` across multiple CI runners until repeated).
- `commit: 59954af`
- `commit: d496f98`
- `commit: 41b1f97`
- `proof: sh tests/verify.test.sh`
