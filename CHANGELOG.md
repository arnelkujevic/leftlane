# Changelog

## 0.4.1, 2026-12-30

- Reject reviewer output containing only Unicode whitespace, including nonbreaking and ideographic spaces, on both default and custom upkeep paths.
- Gemini CLI workspace session retention is configured for 184 days.
- Agent CI runs both hook modes in one client shell. In the benchmark, rounded runner allocation fell from 10 to 6 minutes while workflow wall time rose from 66 to 77 seconds; this reduced runner use, not elapsed time.
- Setup, GitHub CLI merge, and landing-wait guidance now match the implemented behavior.

What changes for people who use Leftlane, newest first. Versions follow [Semantic Versioning](https://semver.org). Before 1.0, a new minor version may change what the setup copies.

## 0.4.0, 2026-12-30

- `upkeep`, `verify`, and `land` use the pinned Go CLI runtime for receipts, deadlines, recovery, summaries, and dry-run/land flow.
- Upkeep is harder to derail: failed probes and protected-rate edits are rejected, writer/publication counts are checked, exhausted work is kept in the offline drill, and SIGTERM handling no longer hangs the term case.
- CI is faster and more observable: agent runs use a per-client matrix with per-client shells, the check job caches the Go build cache, agent variants run in parallel, gate timing artifacts are published, agent clients come from a pinned Nix flake, and the fake model server runs in Go (no Node in the agents job).
- Review fetches less from GitHub by deferring review contents until PR selection.
- `verify.sh --team .` also audits team repository security posture, with Go parity.
- The Copilot CLI bootstrap no longer needs Go.

## 0.3.0, 2026-12-28

- `sh scripts/upkeep.sh ticket 12` does issue 12 instead of the oldest one.
- `sh <kit>/update.sh --undo .` takes the last update back, also after a commit or if it broke off. [docs/upgrade.md](docs/upgrade.md) says what it does not bring back.
- `AGENT_BUDGET_SECONDS` limits the time of all agents in one `upkeep.sh` job together.
- `STRICT_PATHS=1` enforces ticket exclusions. A retry after an interrupted push checks the branch, pull request history and active exclusions before opening a draft.
- `REVIEW_AGENT` selects a separate review command. Use `sh scripts/upkeep.sh review-preflight` to test an isolated runner before enabling `REVIEW_ISOLATION=strict`.
- `sh verify.sh --team .` checks the effective GitHub rules, including required reviews and owner coverage.
- The kit checks shared gate paths, deny rules, secret patterns and timeouts against `scripts/policy.json`. Installed scripts still work on their own.
- Ticket replay ignores a review command inherited from the shell. Use `sh tests/replay.test.sh --trial` for one run with an explicit adapter.
- Client tests now target opencode v2 in standalone mode. Support for v1 has ended.
- The setup gives each rule it keeps in `AGENTS.md` a short reason.
- `verify.sh` also finds processes left behind by a check where `ps` is not allowed, such as in the sandbox of Codex.
- The stop hook keeps the error when a check prints very long lines, and no longer hangs on them.
- If a ticket is too long for the agents, `upkeep.sh` asks you to shorten it and goes on with the next one.
- The push hook also finds the other tokens of GitHub, such as `gho_`, which `gh` logs in with.
- Claude Code and opencode are also stopped when they throw work away with `git -C <folder>`, such as `git -C <folder> clean`.
- The setup adds `.gitattributes`, so that the scripts still run after a checkout on Windows. `verify.sh` looks for it, so add the lines from [docs/setup.md](docs/setup.md) to an installed setup.

## 0.2.0, 2026-12-26

Update an installed setup with `sh <kit>/update.sh .`, where `<kit>` is a fresh copy of this repository. It replaces only the files your project has not changed, names the ones it kept, and adds no new ones. Look at the diff, then commit it.

### New

- `scripts/upkeep.sh` works on your reviews of its own pull requests. Reviews by others are ignored.
- It gives important findings of the second look back to the agent once. If that fails, the change opens as it was, with the findings.
- It locks a ticket, so that two runs do not take the same one. If splitting an epic breaks off, the next run goes on where it stopped.
- It says in the pull request if changed tests also pass without the change, if the change touches what the ticket said not to touch, and if it touches what decides what passes.
- If a ticket is red three times on your machine, it asks you what to do and waits for your answer.
- It saves what went wrong to `.git/upkeep-last`, and keeps the last ten failures.
- The setup copies a pull request template. For teams there is `.github/CODEOWNERS` for the files that decide what passes.

### Safer

- Agents may not force a push, merge through `gh api`, start `scripts/land.sh`, skip the hooks with `git commit -n` or run `git stash clear`. `--force-with-lease` stays allowed.
- The push hook also finds OpenAI project keys, and keys in binary files.
- `scripts/land.sh` leaves a pull request that empties a test or renames it to something like `.bak`.
- `scripts/upkeep.sh` commits no files with names of secrets, such as `.env` or `*.pem`.
- It reads `.agents/review.md` from the default branch, so that a branch cannot switch off its own review.
- `scripts/upkeep.sh` and `scripts/land.sh` stop when the default branch is red on GitHub, or GitHub does not say.
- The stop hook and CI also run `scripts/try.sh`. The stop hook names more files that decide what passes, such as `AGENTS.md` and `CODEOWNERS`.
- `verify.sh` no longer counts a workflow step in a comment, and wants a line in `AGENTS.md` for each MCP server that says what it is for.
- It wants `CLAUDE.md` when Claude Code is set up, because Claude Code reads `AGENTS.md` only through it.
- It checks more of the GitHub rules, that `AGENTS.md` has at most 30 lines and no folder tree, that CI runs `scripts/try.sh`, and for teams the code owners.

### Changed

- `AGENTS.md` holds only what an agent cannot know. The general advice on how to work is gone.
- The second look also gets your comments. It counts and tags its findings, and shows the command and output for each one.
- After two failed fixes, the stop hook asks the agent which assumption both shared.
- Long logs and texts are cut before they go to the agent. It also hears how many minutes it has.
- When everything is green, the stop hook shows the last lines of `scripts/try.sh`. It also notices when a new file becomes executable or stops being it.
- `verify.sh` names words such as MUST and NEVER in capitals in `AGENTS.md`.
- The cleanup also looks for rules and scripts that nobody needs any more.

### Fixed

- The tests pass on macOS, and run there for every pull request.

## 0.1.0, 2026-12-24

The first public version.

- Setup by an agent in any project, new or existing: one check, stop hook, push hook, `AGENTS.md`, CI, Dependabot and an issue form.
- The setup writes the version and what it installed to `.agents/installed`, so that a later version can tell the difference. The update itself does not exist yet.
- `verify.sh` tries every part and says **clear**, **blocked** or **your turn**.
- Claude Code, Codex, Gemini CLI, Grok Build and opencode, tested with the real programs. [docs/ecosystem.md](docs/ecosystem.md) says what each can do.
- `scripts/land.sh` merges pull requests one after another. `scripts/upkeep.sh` does a cleanup or works on a ticket.
