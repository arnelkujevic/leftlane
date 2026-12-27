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

## Operator drill

Run `sh tests/drill.test.sh` to execute the full offline drill (mock GitHub + mock agent + local branch-protection hook) in seconds before running a live pilot. Expected markers:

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
GitHub-reported owner errors block verification. This checks rulesets only.
It cannot prove reviewer independence or test the actual merge decision.

In a disposable repository with equivalent protections, use an existing
non-admin contributor account without bypass rights. Open a test PR touching
scripts/check.sh. Confirm a failing check blocks merging, then fix it and
confirm green CI alone still leaves the merge blocked. Have the existing
owners approve and meet the reported minimum. Confirm merging becomes
available, then push another change and check that approvals are dismissed
and merging is blocked again. Close the PR without merging.
