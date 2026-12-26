# Changelog

What changes for people who use Leftlane, newest first. Versions follow [Semantic Versioning](https://semver.org). Before 1.0, a new minor version may change what the setup copies.

## Unreleased

- `.agents/review.md` tags findings (`Important`, `Nit`, `Pre-existing`) with a leading count, skips generated files and lockfiles, and checks `AGENTS.md` drift; `scripts/upkeep.sh` passes the ticket or pull request body (up to 4000 bytes) to the reviewer and runs one fix pass on `Important` findings before re-checking.
- `scripts/upkeep.sh` takes a per-issue lock (reclaiming stale PIDs) when selecting tickets, and reuses matching existing sub-issues while saving and listing remaining tasks if epic splitting fails.
- `verify.sh` rejects directory trees in `AGENTS.md`, and `SETUP.md` stops asking for duplicated project purpose or generic `"How to work"` boilerplate in `AGENTS.md`.
- `scripts/check.sh` prints `Fix:` hints when `keys`, `names` or `links` fail, and `SETUP.md` asks target checks to say how to fix each failure.
- `scripts/stop.sh` asks the agent to state and test the assumption shared by both failed fixes on the second consecutive red stop.
- `scripts/upkeep.sh` checks added or modified test files against the base commit and warns in the pull request body when `scripts/check.sh` also passes without the code change.
- `scripts/upkeep.sh` also addresses your `CHANGES_REQUESTED` reviews and inline comments on its own `ticket/*` and `upkeep/*` pull requests (up to three commits, ignoring other authors and failing closed on API errors).
- `update.sh` refreshes unchanged Leftlane defaults from a newer kit while keeping project edits, then updates `.agents/installed`.
- `scripts/upkeep.sh` bounds check output (80 lines / 8000 bytes) and PR/issue bodies and comments (16000 bytes with `[truncated]`), archives the last 10 failure logs under `.git/upkeep-last`, and notes in `DRY=1` prompts that nobody will answer questions.
- `.claude/settings.json` and `opencode.json` also deny `git push --force` / `-f`, `gh api */merge*` and `git stash clear*` (leaving `--force-with-lease` and `gh api` reads allowed).
- `SETUP.md` copies `.github/PULL_REQUEST_TEMPLATE.md` (included in `snapshot.sh` and checked by `verify.sh`), and `scripts/check.sh` also checks local links in `.agents/*.md`.
- `scripts/limit` sets `LIMIT_DEADLINE` (epoch seconds) for child processes, `scripts/upkeep.sh` tells the agent how many minutes it has, and `scripts/upkeep.sh` uses the first non-empty line of the agent's answer as the commit subject (prefixed with `Repair the red check: ` for repairs).
- `verify.sh` checks that `AGENTS.md` is at most 30 lines and that the GitHub ruleset also enforces `deletion`, `non_fast_forward`, `dismiss_stale_reviews_on_push`, `required_review_thread_resolution` and `strict_required_status_checks_policy`.
- `scripts/upkeep.sh` refuses to commit secret-named files (except `*.example`) and notes when a ticket changes a path under `### Do not touch`; `scripts/stop.sh`, `scripts/upkeep.sh` and `scripts/land.sh` also flag changes to `REVIEW.md`.
- `scripts/upkeep.sh` (including red pull request repairs) and `scripts/land.sh` stop when the default branch is red on GitHub.
- `scripts/upkeep.sh` stops before starting a new cleanup or ticket when the default branch is red on GitHub.
- `scripts/stop.sh` and `.github/workflows/check.yml` also run `scripts/try.sh`, and `verify.sh` checks that the workflow runs it.
- When `scripts/upkeep.sh` hits a failed agent, red check or failed second look, it saves the outputs to `.git/upkeep-last` and prints the path.
- `scripts/upkeep.sh` reads `.agents/review.md` from the default branch, so a branch cannot weaken or turn off its own second look.
- `scripts/stop.sh`, `scripts/upkeep.sh` and `scripts/land.sh` also flag changes to `AGENTS.md`, `CLAUDE.md`, `CODEOWNERS` and `docs/CODEOWNERS`.
- "How to work" is shorter: only what an agent cannot know, or what a script here needs. General advice is gone.
- The second look has to show the command and its output for each finding, or say that it was not tried.
- `scripts/upkeep.sh` writes into the pull request if the change touches what decides what passes, such as `scripts/check.sh`.
- The cleanup also looks for rules and scripts nobody needs any more.
- `scripts/try.sh` also tries one thing that has to be refused.
- For teams: `.github/CODEOWNERS` for the files that decide what passes. `verify.sh` says if nobody has to follow it, or if there is none.

## 0.1.0, 2026-12-24

The first public version.

- Setup by an agent in any project, new or existing: one check, stop hook, push hook, `AGENTS.md`, CI, Dependabot and an issue form.
- The setup writes the version and what it installed to `.agents/installed`, so that a later version can tell the difference. The update itself does not exist yet.
- `verify.sh` tries every part and says **clear**, **blocked** or **your turn**.
- Claude Code, Codex, Gemini CLI, Grok Build and opencode, tested with the real programs. [ECOSYSTEM.md](ECOSYSTEM.md) says what each can do.
- `scripts/land.sh` merges pull requests one after another. `scripts/upkeep.sh` does a cleanup or works on a ticket.
