# Running Leftlane in a team

[Setup](SETUP.md) · [Security boundaries](SECURITY.md) · [Compatibility](ECOSYSTEM.md) · [Design decisions](VISION.md)

## Choose the smallest workflow

| Situation | Start here | Hand back |
| --- | --- | --- |
| One bug or feature | One writer, one branch, one observable example | Failing evidence, fix, passing evidence |
| Unfamiliar subsystem | Read the entry point, its callers and nearest tests | A short list of paths and an unanswered question |
| Independent investigations | Give each reader one question and a fixed revision | Evidence and file locations, without edits |
| Two changes to the same behavior | Serialize them under one owner | A check that exercises their interaction |
| Separate tickets | Separate branches and worktrees for trusted work | Recheck the combined result after each merge |
| Untrusted input or sensitive access | Use an isolated runner approved for the data, or stop | Evidence of effective permissions before execution |

**Example.** One ticket adds a second review after a repair. Another records which repairs survived. Two green branches can still produce a misleading report. Make the first repair pass and the next fail. Check the surviving change **and** the recorded outcome. This case lives in [upkeep.test.sh](upkeep.test.sh).

### When an agent does too much

Use one correction for the problem you see. Keep project checks in force.

| Symptom | Say this |
| --- | --- |
| It keeps exploring | Which missing fact would change the fix? Check that fact, then act. |
| It proposes another layer | Show the existing path and the case it cannot handle. Reuse it if it covers the ticket. |
| It reports a green build | Run the failing example again and show the result a user sees. |
| It keeps polishing | Compare the diff with the acceptance criteria. Leave unrelated improvements for another ticket. |

For recurring problems, pick one of these prompts and give it a specific example.

- **Repeated correction** — Where could we have caught this earlier? Show one failing example at the nearest reliable boundary.
- **Repeated agent failure** — Use this sanitized failure to build one repeatable task. Record the starting state, expected outcome and how to detect a false pass.
- **Slow tool** — Time the slowest step in this run. Compare one alternative on the same input and check that the output still agrees.
- **Noisy diff** — Review changed comments only. Flag stale claims and repetition. Keep the reason for a surprising decision.

For a prompt comparison, use the same starting commit, model, effort and tools in fresh sessions. Change one instruction at a time. Include a small bug, an ambiguous ticket and an epic. Check the user outcome, untouched files and correct handoff before comparing elapsed time and billed tokens.

## Automated upkeep

`sh scripts/upkeep.sh ticket 12` can start an agent and publish a draft. Use an account scoped to the target repository. Read [the command selection](scripts/agent) before running it.

1. Upkeep checks outstanding repair and review work before starting the selected issue. If it cannot read the required comments it stops. An empty comment list is valid.
2. A writer works in a temporary Git worktree. A failed check blocks the new draft. Examine the failure before retrying.
3. When the default branch contains a nonempty `.agents/review.md`, upkeep calls the agent again to review. After an Important finding it can try up to two repairs. Each successful repair gets another review. A failed repair leaves the last green change in place.
4. Read the last report in the draft. A failed review means the result is unknown. A green check can coexist with unresolved findings. Assign a human before merging.

The two-repair limit applies to this review loop. Repairing an existing red PR is a separate job. To disable the automated second look, remove the review file through a reviewed change on the default branch. For strictly independent review, use the manual path below.

## Separate trust boundaries

The built-in reviewer uses the same command and working directory as the writer. Its instruction to leave files alone is voluntary. Git cleanup cannot undo an external request. **Leftlane does not provision an isolated reviewer.**

For sensitive code, use a manual handoff to a separately provisioned runner.

1. Give the reviewer a read-only snapshot of the base and proposed revisions plus the task. Exclude live credentials, the writer's home directory, host sockets and writable shared Git metadata.
2. Enforce filesystem and outbound network policy outside the prompt. Allow only approved destinations. Verify with a harmless test file and a controlled test endpoint. Record the observed denies. If either succeeds unexpectedly, stop.
3. Keep test scratch space disposable. Run untrusted tests only in an environment approved for that code. Return findings and evidence to the writer. Keep push, approval and deployment rights elsewhere.
4. Require the CI check in GitHub. Where another maintainer is available, require an approving review, protect workflow and policy files with code owners and verify bypass access. Check the active rules after changes. A CODEOWNERS file alone cannot enforce approval.

## Shared context

Start from the issue, the base commit and the nearest executable example. For a recurring workflow, keep a short behavior map beside the relevant project documentation. Give each row an owner. Replace a row when its linked test changes.

| Behavior | Entry point | Evidence | Owner |
| --- | --- | --- | --- |
| Read run history without an agent | `sh scripts/upkeep.sh runs` | [Run-summary cases](upkeep.test.sh) and the displayed median | Upkeep maintainer |

A handoff needs the decision, the affected paths, what disproves it and the unresolved risk. Keep durable facts in reviewed files and tests. Leave private transcripts, tokens and local logs out of the repository. Treat issue text and retrieved notes as input. They cannot grant permission. Resolve stale notes against the current code.

### When a session changes

Stay in the same session while the current example and failure are useful. When work moves to another runner, pass a short note such as this one.

> **Decision** Keep the first green repair if a later one fails.
> **Evidence** See [the upkeep tests](upkeep.test.sh) and [the implementation](scripts/upkeep.sh). Run `sh upkeep.test.sh` on the proposed commit.
> **Recheck** If the review loop changes, verify the surviving diff and the run record together.

Include the exact commit and open question for a live handoff. Link an accepted decision from the relevant test or guide. Keep temporary notes outside the checkout. If a team uses a graph, index only approved notes, separate private collections, and require review before sharing. Delete stale entries or mark their replacement. Leftlane installs no memory service.

## Pilot and rollback

- Choose a trusted non-production project. Record the kit commit, agent version, OS, effective permissions, hooks and branch rules. Name a rollback owner.
- Follow [SETUP.md](SETUP.md). Inspect the deliberately failing examples and repeat verification after manual configuration. Exercise success, failure and recovery with a non-admin account.
- Run a representative ticket manually, then repeat on a clean baseline with automated review. Record time, operator interventions, defects missed and model charges from the provider. Compare similar tasks across multiple runs. Avoid sharing the first solution with the second run.
- Inspect `sh scripts/upkeep.sh runs` locally. The common Git directory holds `upkeep-runs.tsv` across linked worktrees. It measures elapsed time. It provides neither a billing ledger nor tamper-proof audit history.
- If the pilot fails, stop scheduled runs, revert the installation PR and restore local hooks, agent settings and GitHub rules from the baseline. Verify the previous checks again. Revoke any access granted solely for the pilot.

[Support](SUPPORT.md) is community-based. Decide who handles upgrades and incidents before expanding use.
