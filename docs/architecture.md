# How Leftlane checks a change

Each project defines two commands. `scripts/check.sh` builds the project and runs its tests and static checks. `scripts/try.sh` exercises a real use case and a rejected input. A useful gate will fail on the defect the ticket describes. If the behavior is absent from both commands, a passing run can miss it.

```mermaid
flowchart LR
    Client["Agent session"] --> Stop["Supported stop hook"]
    Stop --> Gate["Project checks"]
    Ticket["GitHub issue"] --> Writer["Writer in a worktree"]
    Writer --> Gate
    Gate -->|Feedback| Client
    Gate -->|Passing ticket change| Look["Optional second look"]
    Look --> Draft["Draft with review status"]
    Draft --> CI["GitHub checks and review"]
    CI --> Owner["Maintainer decides whether to merge"]
```

## Interactive work

[Client support](ecosystem.md) varies. With an enabled stop hook, [stop.sh](../scripts/stop.sh) skips a clean checkout already on the default branch and a previously verified tree. Its cache key includes HEAD, tracked changes, untracked contents, file modes and symlink targets. A file change during a successful run prevents that result from being cached. Environment changes can still require a fresh manual run.

The hook runs `check.sh` and, when present, `try.sh` under a shared timeout. [The limiter](../scripts/limit) signals the process group and escalates if it hangs. The client timeout must exceed `CHECK_LIMIT`. The hook returns a bounded failure excerpt and asks the agent to test its assumption on the third attempt. At the retry limit the hook can release control with a red warning. CI remains responsible for blocking a failing PR.

Changes to checks, hooks, templates or client rules merit a closer look even on green runs. [Stop-hook acceptance tests](../acceptance/stop_test.go) and [output tests](../acceptance/stop_output_edge_test.go) exercise the feedback protocol. [Client tests](../tests/agents.test.sh) use real CLIs with a local model stand-in.

## Tickets and epics

[upkeep.sh](../scripts/upkeep.sh) handles one job per invocation.

1. **Select work.** A failing PR it owns or a new owner review can take priority over a ticket. Otherwise it selects an eligible issue by the signed-in user. An open PR, a parent with children, an unresolved question, an open blocker or an active lock can prevent work. Treat ticket text as untrusted input.
2. **Prepare the change.** A ticket lock coordinates workers in this Git checkout. The writer uses a detached worktree. A `Question:` response can pause a ticket. An epic can produce ordered `Task:` sections with `### Done when` criteria. The script creates linked issues and records progress for interrupted splits.
3. **Run the checks.** A failed gate keeps the change out of a new draft. Repeated failures can produce a question for the owner. After a successful check, the script can compare changed tests against the base. Tests that already pass there warrant investigation.
4. **Review the diff.** The review prompt comes from the remote default branch when enabled. The writer command also performs the review unless `REVIEW_AGENT` is configured. The script discards reviewer edits. It can attempt up to two repairs for important findings and recheck the change. A failed repair can leave the last passing version in place.
5. **Inspect the draft.** Read the verified revision, retained repairs, review state and warnings. Review may be disabled, failed, incomplete or still have findings. A draft can exist in all of those cases. A second command alone provides no sandbox or GitHub approval.

Use `STRICT_PATHS=1` to refuse publication when the final diff touches a listed `### Do not touch` path, including a deletion or either side of a rename. Without strict mode the report warns about matches. This check covers publication of the final diff. It cannot stop intermediate writes or reads.

`sh scripts/upkeep.sh runs` summarizes local receipts, including elapsed time and retained repairs. Failure transcripts can contain sensitive data. See [operations](operate.md) for reviewer isolation, incident response and [interrupted publication](operate.md#interrupted-ticket-publication). [Ticket tests](../tests/upkeep.test.sh) use a local remote and simulated agents.

## Merging reviewed pull requests

A maintainer starts [land.sh](../scripts/land.sh) with PR numbers after review. It processes them in order and can push updates and merge. It skips drafts, forks, the wrong base, requested changes, protected gate edits and certain test removals. It can call an agent for conflicts. Set `AGENT=none` to leave conflicts for manual resolution.

The script integrates the default branch, runs `scripts/check.sh`, waits for GitHub checks, checks whether the base moved and passes `--match-head-commit` when merging. Its initial review check rejects `CHANGES_REQUESTED`. A missing approval can still pass that check. Configure required approvals and status checks on the server. [Merge tests](../tests/land.test.sh) describe the cases exercised locally.

## What to verify before trusting a project

| Control | Evidence to look for | Limit |
| --- | --- | --- |
| Project tests | A known defect and a run with tests disabled both fail | Missing acceptance criteria can pass |
| Client rules | Test the actual client, operating system and sandbox | A worktree shares host credentials and network access |
| Push hook | A direct push and a planted key removed in a later commit are rejected | Local hooks can be bypassed and patterns miss unknown secrets |
| GitHub policy | Read active rules and test an unapproved PR against the protected branch | A checked-in ruleset or CODEOWNERS file alone enforces nothing |

[Setup](setup.md) supplies `verify.sh` with two project-specific fault patches. The verifier uses disposable clones to probe controls, including missing runners, timeouts and push hooks. [Verifier tests](../tests/verify.test.sh) inject broken setups. Follow up on each `blocked` or `your turn` result before trusting that control.
