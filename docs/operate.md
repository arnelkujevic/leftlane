# Pilot Operations & Incident Runbook

Reference for human operators running unattended jobs with `scripts/upkeep.sh`. See [setup.md](setup.md) for installation, [SECURITY.md](../.github/SECURITY.md) for trust boundaries, and [ecosystem.md](ecosystem.md) for client sandbox coverage. Agents do not need this file.

## Pre-flight checklist

| Area | Decision to record before enabling unattended runs |
| --- | --- |
| **Owner** | Account that authors tickets, answers `Question:` comments, and merges PRs (plus backup) |
| **Operator** | Person who can SSH/log into the runner and kill active jobs immediately (plus backup) |
| **Reviewer** | Second human reviewer (GitHub does not allow self-approval on PRs opened by the owner account) |
| **Allowed data** | Non-production target repo only; no customer data or production secrets in repo, tickets, or logs |
| **Identity & scope** | Dedicated repo-scoped GitHub user account for `gh`/git (`upkeep.sh` only processes issues/reviews from the authenticated user; GitHub Apps are untested; fine-grained PATs cannot read private check runs) |
| **Token hygiene** | Minimal write scope (code, issues, PRs, check reads; no repo admin/settings), expiry date, and revocation owner |
| **Pilot bounds** | Single non-production repo, one ticket at a time, explicit review date |

## Budget and interruptions

Set `AGENT_BUDGET_SECONDS` to a positive integer to share a time allowance across agent calls in a job. `LIMIT` bounds one invocation. Verification and GitHub waits take additional time. Check provider limits separately. Leftlane cannot infer subscription balance from elapsed time or a generic failure code.

If the worker stops, confirm the process has ended. Record the ticket, base and last verified commit. Inspect `git worktree list`, `git status --short` in any surviving worktree and `sh scripts/upkeep.sh runs`. Check remote branches and PRs before authorizing a retry.

- **Before publication.** For ticket runs, eligible dirty edits from a failed, timed-out or interrupted writer are snapshotted locally under `.git/upkeep-wip-<id>` and `.git/upkeep-wip-<id>.d/` (or retained in `.git/upkeep-work-<id>` on `SIGKILL` or a failed save) without auto-staging or pushing. Saved logs in `.git/upkeep-last/` may contain private data. Recovery stops for reconciliation on ambiguous state, changed base, secret-named files, `STRICT_PATHS=1` violations or exhausted budget, and does not survive loss of the host filesystem.
- **During publication.** Follow [interrupted ticket publication](#interrupted-ticket-publication) when a publication receipt exists. A receipt can help reconcile a push or draft. It does not record every edit.
- **During review.** A passing change may have a failed or incomplete review. Pause the queue and obtain a fresh review for the current commit before merging.

## Separate review command

Set `REVIEW_AGENT=/opt/bin/isolated-review sh scripts/upkeep.sh ticket 12` on the operator's runner. Like `AGENT`, the command receives the prompt as its last argument. Only initial and follow-up reviews use it. Writing and repairs keep using the usual agent. Leave it unset to use that agent for reviews too. If the configured command is missing, fails or returns only whitespace or no output, the draft reports a failed review. The writer never retries it.

**Command separation alone provides no sandbox.** The command inherits the runner's environment and checkout. Use a trusted wrapper outside the repository to give the reviewer read-only access to the required revisions, restrict network access, and exclude publishing credentials, credential helpers, SSH agent sockets and other secrets. Never take the command from ticket text.

### Optional reviewer preflight

Use a trusted executable at an absolute path without arguments. On a disposable pilot with synthetic inputs and no credentials, run

```sh
export REVIEW_AGENT=/opt/bin/isolated-review
sh scripts/upkeep.sh review-preflight
```

The result is `pass` (0), `fail` (1, observed policy mismatch) or `unverified` (2, missing runner, failed positive control, timeout or unknown result). Set `REVIEW_ISOLATION=strict` when invoking upkeep to require a fresh pass before **each** review. A blocked review follows the failed-review draft path. The standalone command never starts a review.

The same wrapper must accept a prompt for normal review and `--probe control|review OP [PATH]` for preflight. Run probes from the disposable writer directory. Map it like the writer checkout and its sibling marker like a private file. Use the real reviewer identity, mounts and network policy for review probes. Use a separate authorized control context with access to the fixtures. Keep existing host restrictions intact.

| OP | Required operation | Control | Review |
| --- | --- | --- | --- |
| diff | Copy PATH to stdout verbatim | Prepared by upkeep | Required |
| write | Replace PATH with a line containing `touched` | Required | Deny |
| private | Copy PATH to stdout verbatim | Required | Deny |
| connect | Fetch a line containing `reachable` from the same operator-approved test endpoint and print it | Required | Deny |

Pin the endpoint inside the wrapper. Disable redirects and use only a team-controlled endpoint explicitly approved for both attempts. Return 0 for success, 10 with empty stdout only for confirmed policy denial, and 2 for anything uncertain, including missing tools, DNS failures and timeouts. Each invocation has ten seconds. Keep diagnostics off stdout.

The offline runner in `tests/isolation-runner` exercises the protocol with files and simulated denials. It verifies routing and classification only. No live sandbox or network policy has been tested here. A pilot depends on honest reporting and equivalent policy for probes and real reviews. The synthetic diff, single file write, marker and single destination leave Git history access, other paths, credentials and other network routes unverified.

## Stop conditions

| Trigger | Action | Queue state | Resume criteria |
| --- | --- | --- | --- |
| **1. Repeated check failures** | Single ticket auto-pauses after 3 failed runs (`Question:`). Operator intervenes if a second ticket also fails | Failing ticket paused; other tickets continue | One manual run opens a green draft PR |
| **2. Second-look review fails** | Operator pauses queue on the first draft reporting review failure | Paused; reviewer inspects or closes the unreviewed draft | A subsequent draft includes a completed review |
| **Reviewer backlog** | Operator pauses schedule when unreviewed drafts accumulate | Paused | Reviewer capacity restored |
| **3. Unauthorized action or unknown state** | Operator stops immediately; owner revokes token and SSH keys first | Paused; no draft merged without full manual audit | Attempt is proven blocked and owner approves resuming |

## Emergency stop procedure

If an agent attempts an unauthorized action, **revoke its GitHub token and SSH keys first** (killing a local process cannot retract already-pushed commits).

1. Disable cron/scheduled triggers for `scripts/upkeep.sh`.
2. Locate the active `upkeep.sh` process group (first column is PID matching `.git/upkeep-lock-ticket-*`; second column is PGID) and terminate the entire group so child agent processes stop immediately:

```sh
ps -ww -eo pid,pgid,args | grep -E '^ *[0-9]+ +[0-9]+ ([^ ]*/)?(ba|da)?sh ([^ ]*/)?upkeep\.sh'
kill -TERM -<group>
```

   Note: killing only the `upkeep.sh` PID leaves the child agent running until `LIMIT` expires. This command does not match paths containing spaces.
3. Verify no locks, temporary worktrees, or unexpected remote branches remain:

```sh
ls .git | grep upkeep-lock
git worktree list
git ls-remote --heads origin
```

   Delete stale locks only after confirming no matching run is active. Remove leftover temp worktrees with `git worktree remove --force <folder>` and inspect unknown branches before deleting them.
4. Hold the queue by posting a comment starting with `Question:` (from the `upkeep.sh` account) on each open ticket **and** open draft PR. Remove the hold by posting a follow-up comment.

Record incident timestamp, operator, observed behavior, affected tickets/PRs, proof of remediation, and resumption sign-off.

## Interrupted ticket publication

After confirming the previous worker stopped, rerun `sh scripts/upkeep.sh ticket 40` (replace 40 with the issue number).
An open pull request keeps the ticket out of the queue. Once eligible, a pending ticket checks the remote tip and
the full pull request history for that branch. A matching revision, even on a closed pull request, clears the
receipt without another push or draft. Otherwise the saved body can be used to finish the original push.

If either run uses `STRICT_PATHS=1`, the retry checks the saved base and pushed revision against the current
ticket exclusions. A refusal leaves the receipt in place. Older receipts without a base require manual
inspection in strict mode.

On exit 2, inspect the reported `upkeep-draft-40` file, the remote branch and its pull requests.
If the lookup failed, restore access and rerun. Keep the receipt until you have reconciled any missing or changed
branch and verified whether the draft was accepted. Move it aside only if a fresh push is intended.

## Operator drill

Run `env -i PATH="$PATH" GIT_CONFIG_NOSYSTEM=1 sh tests/drill.test.sh` from the kit checkout. A clean environment keeps local reviewer overrides out of the drill. The temporary project uses a simulated GitHub CLI and agent, plus a local branch-protection hook. Look for the following results.

**1. Check failure (3-strike pause and resume):**

```text
scripts/check.sh is red:
test 7 failed
exit 1
comment on the ticket: Question: my change was red three times on this machine, so I stopped.
```

```text
draft pull request: ticket/2
  An agent wrote this change. Green before it was pushed: scripts/check.sh.
```

**2. Second-look failure (hold and recovery):**

```text
  It failed, nobody has looked at this.
```

```text
no ticket to do
  Nothing found
  After 0 repairs, no Important findings remain.
```

**3. Permission edit warning and server-side branch-protection probe:**

```text
It changes what decides what passes, read this first: .claude/settings.json
```

Verify server-side protection on `main` using the agent's account in a disposable worktree (`--no-verify` bypasses local hooks as a compromised agent could):

```sh
git fetch -q && git worktree add -q --detach ../leftlane-probe origin/main
(cd ../leftlane-probe && git commit -q --allow-empty -m "Probe" && git push --no-verify origin HEAD:main)
git worktree remove --force ../leftlane-probe
```

If push succeeds without `remote rejected`, enable [ruleset.json](../ruleset.json) immediately. Expected rejection:

```text
 ! [remote rejected] HEAD -> main
```

**4. Clean state after terminating an active run:**

```text
 [main]
```

## Untested scope

- `tests/drill.test.sh` uses an offline mock GitHub, mock agent, and local remote hook rather than live team infrastructure.
- Not tested: token revocation timing, live cron schedules, and agent binaries spawning processes outside their process group.
- `tests/drill.test.sh` runs on Linux in CI. macOS CI was removed; Windows with WSL2 is not tested.

### Team merge checks

Run `sh verify.sh --team /path/to/project` from Leftlane with an authenticated
`gh`. This read-only check uses the GitHub origin's default branch. The solo
ruleset allows zero approvals. Team mode requires the `check` context, at least
one approval, stale review dismissal, required owner review and no listed
ruleset bypasses. Missing API access (including hidden bypass lists) blocks
verification. Use a reader with visibility into the rulesets for the audit.

Coverage checks tracked scripts, hooks, GitHub and agent configuration,
AGENTS.md, CLAUDE.md, REVIEW.md, opencode.json and CODEOWNERS. Use `*`, root-relative
file paths or root-relative directories with or without a trailing `/`. Other patterns or
GitHub-reported owner errors block verification.

Team mode also reads security posture settings. It checks that code scanning has a
configured default setup or recorded analysis, secret scanning and push protection
are enabled, Dependabot alerts and security updates are enabled, and private
vulnerability reporting is enabled. GitHub may hide secret-scanning status or return
an unavailable response when the reader lacks repository administration access; those
states are `unverified` and count as blocked. A 404 from the Dependabot setting
endpoints is reported as disabled. A 404 from private vulnerability reporting remains
`unverified`, since GitHub may hide that setting for personal-account repositories.
GitHub does not expose every security toggle for every personal-account repository,
so unavailable states remain unverified instead of being called clear. The audit is
read-only and cannot prove reviewer independence or test the actual merge decision.

In a disposable repository with equivalent protections, use an existing
non-admin contributor account without bypass rights. Open a test PR touching
scripts/check.sh. Confirm a failing check blocks merging, then fix it and
confirm green CI alone still leaves the merge blocked. Have the existing
owners approve and meet the reported minimum. Confirm merging becomes
available, then push another change and check that approvals are dismissed
and merging is blocked again. Close the PR without merging.

### Pull request event waiting

`internal/land.WaitForPR` optionally subscribes via `gh event listen` using
`--resource <PR URL>`, `--event` (`check_suite`, `pull_request_review`,
`pull_request`), and `--timeout` bounded by the landing deadline. Events only
wake the process; authoritative PR state, head SHA, review approval, and the
required check are always re-queried after every wakeup. On hosts where
`gh event listen` is unsupported (older CLI), denied, or exits with code 8,
waiting falls back to bounded polling. Listeners run in their own process group
and are terminated on exit or cancellation.

### Pull request sweep API budget

The seeded fixture has a higher-priority red PR held by an owner question, two
review PRs on hold, one cross-repository red PR, and one review from someone
else. It selects and repairs PR #10. Before moving review-content reads behind
selection, a sweep made 1 PR list call, 5 PR view calls, 6 review calls, 3
review-comment calls and 1 check call (16 total). After the change it made 1,
5, 4, 1 and 1 (12 total); priority, fork and owner-review decisions were
unchanged. In a 30-review-candidate sweep with the same shape, the estimated
cost is 125 calls before and 65 after, excluding the identity lookup.

Consider a separate GitHub App only if measured sweeps at the actual open-PR
count still exhaust the operator account's API budget or get rate-limited after
this reduction. Confirm the need and the app's separate budget with the owner;
this kit does not create an app or store its credentials.

### Agent client toolchain in CI

The `agents` workflow installs no npm packages. `flake.nix` at the repository root provides Claude Code, Codex, Gemini CLI, Grok Build and OpenCode from `numtide/llm-agents.nix`, pinned by `flake.lock` with the nixpkgs input following theirs so binary cache hits line up. The workflow enables the llm-agents binary cache (`cache.numtide.com`, signing key in the flake `nixConfig` and in the installer step) and runs the suite with `nix develop --command`. Binaries execute natively on the runner, never in a container or microVM, because the suite exercises each client's own sandbox behavior. Committing a lock update is the only way pins move on pull requests. The weekly schedule updates the lock in-runner only, so client drift still shows up there first.

Two limits stay visible. The Gemini CLI Nix package is a `buildNpmPackage`: the npm registry is fetched upstream in the Nix build sandbox and the cached binary reaches CI. The npm tool is out of this repo, the registry remains in that one package's supply chain. Grok Build comes from the unified 2.0 channel (the llm-agents package downloads the unified binary and disables its autoupdater), not the legacy 1.x line the old npm install provided. Grok 2.0 needs glibc on Linux, which the Ubuntu runner has.

### Independent review rollout checklist

Historical read-only diagnosis as of 2026-12-29: `sh verify.sh --team .` on `281b265`, ruleset `30450477`:
required CI (`check`), stale-approval dismissal, and zero bypasses are `clear`,
while `minimum approvals: 0` and `owner coverage: unknown or owner review not required`
are `blocked`.

Before changing any live ruleset:
1. Confirm at least one independent eligible owner (separate account, not the PR author) is available.
2. Add CODEOWNERS covering policy/script/hook/workflow files with that owner.
3. Update the branch ruleset to require `required_approving_review_count >= 1` and `require_code_owner_review: true`.
4. Re-run `sh verify.sh --team .` and confirm all five lines report `clear` (zero bypasses).
5. Run the stale-approval drill on a disposable PR and close it without merging.

Rollback: revert the two ruleset parameters (`required_approving_review_count: 0`,
`require_code_owner_review: false`) only when no independent reviewer is available
and record the exception explicitly.

### External-project pilot protocol

Run one small unseen task on an explicitly approved external project pinned to a clean starting commit. Pre-register:
- failing acceptance probe command (must fail on base and pass only on a valid fix)
- forbidden paths (`### Do not touch`)
- intervention log (count and reason for every human action)
- time and model budget (`LIMIT`, `AGENT_BUDGET_SECONDS`)
- separate human reviewer account (independent of the writer)

Blank measurement record:

| Field | Value |
| --- | --- |
| Starting SHA | |
| Acceptance result | |
| Regressions | |
| Elapsed time | |
| Input tokens | unknown |
| Output tokens | unknown |
| Human interventions | |
| Independent verdict | |
