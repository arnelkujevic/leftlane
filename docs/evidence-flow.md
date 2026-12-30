# Integrated Evidence Flow (Handover for Next Session)

This replaces the closed passive `skills/*/SKILL.md` approach (PR #123, branch `feat/issue-89-optin-skills`) with executable checks and mechanical receipts directly inside Leftlane's flow. Default prompts (`AGENTS.md`, `.agents/*.md`) stay unchanged (0 bytes added).

## Why PR #123 was closed

- `skills/*/SKILL.md` contradicted Leftlane's own rule to enforce mechanically instead of adding prompt prose.
- Static pass counts in Markdown go stale immediately (PR #123 listed `638 ok` while current suites report more).
- Issue #89 only used `skills/` because edits to `.agents`, `scripts`, and `.github` were forbidden in that ticket.

## What is now directly in the flow

1. **Mechanical evidence header in [upkeep.sh](../scripts/upkeep.sh)** (every Draft PR opening):
   - `- Verified revision: <sha>`
   - `- Base: <base-sha>`
   - `- Checks: <scripts that passed>`
   - `- Base test check: red on base | passed on base (warning: did not fail before the change) | unknown (...)`
   - `- Repairs kept: <count>`
   - `- Review: <state>`
   - `- Live model / host sandbox: unknown (not verified offline)`
2. **Live subsystem status in `leftlane goals [dir]` ([goals.go](../internal/cli/goals.go))**:
   - Checks that every proof file for `snapshot`, `policy`, `gate`, `stop-push-limit`, and `upkeep-context` exists (fails closed with exit `1` if missing).
   - Measures live byte counts for `AGENTS.md` and `.agents/*.md` instead of hardcoding numbers.
   - Reports `live_model_pass_rate`, `live_token_usage`, and `real_reviewer_host_sandbox` as `unknown` until measured live.
   - Offline, read-only, zero side effects.

## Historical PR map (2026-12-29 snapshot)

PRs #124–#126 later merged; #123 later closed without merge. This is a historical record, not the current PR queue.

| PR | Branch | Scope | Overlap |
| --- | --- | --- | --- |
| #124 | `fix/auftrag-a-offline-quota` | Isolate offline fixtures and `verify.sh` fake runs from inherited `REVIEW_AGENT` / `AGENT` / upkeep env | None with #125/#126/this PR |
| #125 | `fix/auftrag-b-precommit-recovery` | Retain pre-commit ticket edits as archive snapshot + live worktree for `SIGKILL`, with guards and reconciliation | Overlaps `scripts/upkeep.sh` and `tests/upkeep.test.sh` with this PR |
| #126 | `docs/auftrag-c-readme-and-docs` | Updated `README.md`, `docs/*`, `.github/CONTRIBUTING.md` | If #125 merges before #126, update the pre-commit recovery note in #126 |
| #123 | `feat/issue-89-optin-skills` | Closed reference only; `fetch-depth: 0` is no longer required without `skills/` commit-citation checks | Closed |

## Historical next steps (2026-12-29)

These were recommendations at capture time; the project state has since changed.

1. Merge order (manual human review/merge only): #124 first, then #125, rebase this PR onto updated `main` (tiny `scripts/upkeep.sh` + `tests/upkeep.test.sh` rebase), then reconcile #126's pre-commit recovery sentence.
2. Add optional `--json` output to `leftlane goals` so CI/tooling can consume subsystem checks without parsing TSV.
3. Add a small paired timing comparator (offline, consuming two `LEFTLANE_TIMINGS` directories) to enforce `n >= 3` paired medians before speed claims.
4. Keep `fetch-depth: 0` out of `.github/workflows/check.yml` unless a real active check requires historical commits.
5. Do not add a `skills/` directory or grow default prompts without an explicit decision.

## Verification

```sh
GOPROXY=off go test ./...
sh scripts/check.sh && sh tests/stop.test.sh
```

Live model trials and real host sandbox verification remain `unknown` in offline runs.
