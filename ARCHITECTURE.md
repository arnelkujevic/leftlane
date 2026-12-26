# Architecture

Leftlane replaces prose rules with executable gates that run inside the repository and fail fast when an agent or change breaks an invariant. Natural-language instructions drift with context length and behave differently across models; hooks, sandboxes, lints, and mutation tests do not.

## Five-Layer Defense in Depth

1. **Reversible autonomy and irreversible locks**
   - Agents execute normal commands inside their native sandbox without prompts.
   - Only irreversible actions (deleting uncommitted work, force-pushing, skipping hooks, reading `.env` secrets, self-merging) are denied across `.claude/settings.json`, `.codex/rules/default.rules`, and `opencode.json`.
   - `scripts/check.sh` enforces parity between Claude's `Bash(...)` deny rules and `opencode.json`.

2. **Turn-level stop gate and circuit breaker**
   - `scripts/stop.sh` intercepts turn completion across Claude Code, Codex, Gemini CLI, and Grok Build.
   - It runs `scripts/check.sh` and `scripts/try.sh` inside a process-group timeout (`scripts/limit`) so hung child processes are terminated cleanly.
   - It hashes `HEAD`, binary diff, untracked file contents, file modes, and symlink targets into `.git/agent-check/green`. Unchanged green states skip redundant runs, and mid-check mutations cannot stamp a broken state as green.
   - After two consecutive red attempts, strike three asks the agent to test the shared assumption behind both failed fixes. After three consecutive red attempts, it stops blocking and notifies the owner that the work is still red.

3. **History-wide push gate**
   - `.githooks/pre-push` blocks pushes to the default branch (`main`, `master`, or `origin/HEAD`).
   - It scans every unpushed commit message and added diff line, including binary files containing NUL bytes, so a leaked key cannot slip through even if a later commit deleted it.

4. **Adversarial self-verification**
   - `verify.sh` does not trust config files on disk. It clones the repository into throwaway directories and attacks the setup: removes the test runner from `PATH`, hangs a child process, switches off all tests via patch, plants a domain fault patch, pushes to the default branch, commits a key in history, and probes agent hooks and deny rules.
   - Each check reports `clear` (caught), `blocked` (needs fixing), or `your turn` (requires human action).

5. **Tamper-resistant unattended loop and merge queue**
   - `scripts/upkeep.sh` runs in an isolated worktree and never merges. It loads `.agents/review.md` from the default branch so a branch cannot rewrite or disable its own second-look reviewer.
   - When tests change, it tests whether they already pass on the base commit without the code change and flags suspicious warnings, gate-file edits, and `Do not touch` violations in the draft pull request body.
   - `scripts/land.sh` refuses pull requests that delete, empty, disable, or rename test files away, or that modify gate files without human review.

## Verification

- `scripts/check.sh` is the single project gate run by humans, stop hooks, and CI. It checks shell/perl syntax, secret keys, markdown links, repository-name drift, POSIX portability, template cleanliness, cross-file parity, external URLs in agent-facing docs, and the test suites (`verify.test.sh`, `land.test.sh`, `stop.test.sh`, `upkeep.test.sh`, `cleanup.test.sh`).
- `scripts/try.sh` exercises the repository like a user on a minimal project.
- `agents.test.sh` and `agents.test.mjs` run all five real agent CLIs against a local zero-token mock LLM server to verify `AGENTS.md` loading, stop-hook retries, deny rules, and sandbox boundaries.
