# Architecture & Workflows

Leftlane's design rests on one rule: **never rely on a prompt sentence for anything a script, hook, or CI check can enforce.**

Prompts degrade as context grows and behave differently across models. Leftlane compiles repository safety into five deterministic layers, then proves those layers work using fault injection.

---

## System Overview

```mermaid
flowchart TD
    subgraph Entry["Entry Points"]
        Dev["Interactive Developer Session"]
        Issues["GitHub Issues (Bug / Task / Epic)"]
        Land["Human runs scripts/land.sh"]
    end

    subgraph Local["Local Execution & Guardrails"]
        Client["Agent Client + Native Sandbox + Deny Rules"]
        Upkeep["scripts/upkeep.sh (Isolated Worktree)"]
        Stop["scripts/stop.sh (Tree Hash + 3-Strike Breaker)"]
        Limit["scripts/limit (Process-Group Timeout)"]
        Gate["scripts/check.sh + scripts/try.sh"]
        PrePush[".githooks/pre-push (Branch + History Secret Scan)"]
    end

    subgraph Remote["GitHub Enforcement"]
        PR["Draft / Open Pull Request"]
        CI[".github/workflows/check.yml"]
        Rules["Branch Ruleset (ruleset.json)"]
        Main["Protected Default Branch (main)"]
    end

    Dev --> Client
    Issues --> Upkeep --> Client
    Client -->|"Says done"| Stop --> Limit --> Gate
    Gate -->|"Red (max 3x)"| Client
    Gate -->|"Green"| PrePush --> PR
    Upkeep -->|"2nd-agent review from main"| PR
    PR --> CI --> Rules
    Land -->|"Conflict solve + re-check + test-guard"| Rules --> Main
```

---

## Core Workflows

### 1. Interactive Coding Loop (`scripts/stop.sh`)

When you code interactively with Claude Code, Codex, Gemini CLI, or Grok Build:

1. **Autonomy inside the sandbox**: Client configs (`.claude/settings.json`, `.codex/config.toml`, `.codex/rules/default.rules`, `.gemini/settings.json`, `opencode.json`) allow normal project commands while denying irreversible commands (`git reset --hard`, `git clean`, `git push --force`, `--no-verify`, `.env` reads, `gh pr merge`, `scripts/land.sh`).
2. **Fast-path caching**: On turn end, `scripts/stop.sh` computes a deterministic hash of `HEAD`, binary diff, untracked file contents, executable bits, and symlink targets. If the working tree is clean on `main` or already matches `.git/agent-check/green`, the hook exits immediately without wasting time.
3. **Real verification under timeout**: Otherwise, `scripts/stop.sh` runs `scripts/check.sh` and `scripts/try.sh` through `scripts/limit` (which puts the command in its own process group so hanging child processes are terminated with `SIGTERM` -> grace period -> `SIGKILL`).
4. **Mid-check mutation guard**: If a file changes while `check.sh` is running, the pre-check hash is NOT cached as green.
5. **3-strike circuit breaker**:
   - Strikes 1 and 2: returns `{"decision":"block","reason":"..."}` with the truncated last 80 lines / 8 KB of output so the agent fixes the failure.
   - Strike 3: injects an explicit prompt requiring the agent to state and test the shared assumption behind both failed attempts before trying again.
   - After 3 consecutive reds: releases control with a `systemMessage` telling you the work is still red, preventing infinite token burn.
6. **Gate-file visibility**: Even on green, if the branch edited any gate/hook/config file (`scripts/*`, `.github/*`, `.githooks/*`, `.agents/*`, `AGENTS.md`, `CLAUDE.md`, agent configs), the hook surfaces those exact paths in `systemMessage`.

---

### 2. Unattended Tickets, Epics & Review Loop (`scripts/upkeep.sh`)

`scripts/upkeep.sh` turns GitHub Issues into reviewed **Draft PRs** without touching your active checkout and **never merges**.

```mermaid
flowchart TD
    Start["sh scripts/upkeep.sh ticket"] --> Pri1{"Own open PR red\nor has new owner review?"}
    Pri1 -->|"Yes"| Repair["Checkout PR branch in worktree\nFix red CI or address review (max 3x)"]
    Pri1 -->|"No"| MainCheck{"Is main green\non GitHub?"}
    MainCheck -->|"No / unknown"| Stop1["Stop immediately"]
    MainCheck -->|"Yes"| Pick["Pick oldest eligible owner-authored issue\n(no open PR, no sub-issues, no blockers, no active lock)"]
    Pick --> Lock["Acquire atomic PID lock in .git/"]
    Lock --> Agent["Run agent with .agents/ticket.md in isolated worktree"]
    Agent --> Kind{"Agent output"}
    Kind -->|"Question: ..."| Comment["Post Question comment on issue\nWait for owner reply"]
    Kind -->|"Task: ... (Epic split)"| Split["Create GitHub sub-issues\nChain with blocked_by (resumable)"]
    Kind -->|"Code changes"| Verify["Run scripts/check.sh + scripts/try.sh"]
    Verify -->|"Red 3x"| Comment
    Verify -->|"Green"| Review["2nd agent reviews diff using .agents/review.md from origin/main"]
    Review -->|"Important finding (max 2 passes)"| Fix["Agent fixes Important findings + re-runs checks + re-reviews"]
    Fix --> Draft
    Review -->|"Clean / Nits only"| Draft["Push branch + open Draft PR with audit warnings"]
```

**Key design choices in `upkeep.sh`:**

- **Priority order**: Repairing its own failing PR comes first, then addressing your new review comments on its own PR, then picking the oldest eligible ticket.
- **Trust boundary**: Only issues and comments authored by the authenticated owner account are processed, so strangers in a public repo cannot inject prompts via issues.
- **Epic decomposition**: Epics (`"The epic is done when"`) are never coded in one shot. The agent outputs structured `Task:` blocks (validated to contain non-empty `### Done when`), and `upkeep.sh` creates linked GitHub sub-issues chained with `blocked_by`. Partial API failures are checkpointed on disk and resumed on the next run without re-invoking the agent.
- **Tamper-resistant second look**: `.agents/review.md` is loaded from `origin/main` via `git show`, never from the PR branch, so a branch cannot weaken or disable its own reviewer. The reviewer's workspace edits are wiped with `git reset --hard` (report-only).
- **Automated audit warnings in the PR body**:
  - Checks whether newly added/modified test files already pass on the base commit without the code change (catches tautological tests).
  - Lists any edited gate/policy files (`scripts/*`, `.github/*`, hooks, agent configs).
  - Lists any modified paths that appeared under `### Do not touch` in the issue body. Set `STRICT_PATHS=1` to refuse publication instead if the final tree differs from the base on any matching path, including deletions and either side of a rename.
- **Observability**: Every run records timing, outcome, Important findings, and retained repairs to `.git/upkeep-runs.tsv` (`sh scripts/upkeep.sh runs`), and archives up to 10 failure transcripts under `.git/upkeep-last/`.

---

### 3. Safe Sequential Merge Queue (`scripts/land.sh`)

Merging is always initiated by a human (`sh scripts/land.sh 41 42 43`). For each PR in order:

1. Verifies `main` is green on GitHub and the PR is open, non-draft, non-fork, targeting `main`, and has no `CHANGES_REQUESTED`.
2. **Gate & test-tampering block**: Refuses to auto-merge any PR that modifies gate/hook/config files OR deletes, empties, symlinks, disables (`.bak`, `.skip`, etc.), or renames away test files. (Normal edits to existing test files are allowed and highlighted in the output.)
3. Reuses one clean detached worktree, merges `origin/main` into the PR branch, and if conflicts occur, invokes `scripts/agent` restricted strictly to conflicted files (verified by diffing before/after trees).
4. Runs `scripts/check.sh` locally under timeout, pushes the merge commit if needed, waits for GitHub CI checks, verifies `main` did not move concurrently, and merges with `--match-head-commit`.

---

## Five-Layer Defense & Threat Boundaries

| Layer | Mechanism | What it prevents | What it cannot prevent alone |
| --- | --- | --- | --- |
| **1. Client sandbox & deny rules** | Native sandboxes + JSON/TOML deny lists | Accidental destructive git commands, `.env` reads, writes outside repo | Host network exfiltration or clients without sandboxes (`opencode`, Grok Build) |
| **2. Stop hook** | `scripts/stop.sh` + `scripts/limit` | Premature "done" on red checks, hung test runners, infinite retry loops | Client without stop-hook support (`opencode`) |
| **3. Push hook** | `.githooks/pre-push` | Direct push to `main`, secrets anywhere in unpushed commit history or binaries | Deliberate `git push --no-verify` by a compromised shell |
| **4. Unattended audit** | `scripts/upkeep.sh` + `scripts/land.sh` | Self-disabled review, tautological tests, deleted tests, silent gate edits | Malicious code executed inside `scripts/check.sh` on the host |
| **5. Server-side GitHub** | `check.yml` + `ruleset.json` + `CODEOWNERS` | Bypassing local hooks to merge red or unreviewed code into `main` | Admin bypass or misconfigured repository settings |

---

## Adversarial Self-Verification (`verify.sh`)

Most agent setups fail silently because nobody tests their hooks until an accident happens. `verify.sh` treats the setup itself as code under test.

Given a configured repo and two external patches (`no-tests.patch` and `fault.patch`), `verify.sh` creates throwaway clones and actively probes every control:
- Deletes the test runner from `PATH` with an empty `HOME` -> verifies `check.sh` turns red.
- Replaces the test runner with a script that spawns a hanging grandchild -> verifies `stop.sh` + `limit` kills the entire process group and blocks the agent.
- Applies `no-tests.patch` and `fault.patch` -> verifies `check.sh` catches both.
- Commits a fake API key and deletes it in a second commit -> verifies `.githooks/pre-push` still blocks the push.
- Attempts a push to the default branch -> verifies `.githooks/pre-push` blocks it.
- Invokes each configured client's stop hook on red, 3x consecutive red, green, and post-green mutation -> verifies exact JSON protocol.
- Validates `AGENTS.md` (<= 30 lines, no directory tree, runnable `sh` commands, documented MCP servers), workflow hardening, `.agents/installed` snapshot integrity, `upkeep.sh` ticket/epic parsing, and live GitHub branch rulesets.

In addition, Leftlane's own CI verifies all five real client binaries (`claude`, `codex`, `gemini`, `grok`, `opencode` v2) against a local zero-token mock LLM server (`tests/agents.test.sh` + `tests/agents.test.mjs`).
