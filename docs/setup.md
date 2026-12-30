# Project Setup Runbook

Agent specification for installing Leftlane into a target repository (see [architecture.md](architecture.md) for how the controls work). Run on a new branch. `<kit>` is a local clone of Leftlane outside the target repository. Abort if unrelated uncommitted changes exist. Preserve working existing controls.

Pinned projects use a POSIX shell, Git, the verified Leftlane CLI, project tools and client CLIs. Live ticket, upkeep and merge operations also need an authenticated GitHub CLI. Go, Perl and jq remain kit test dependencies; pinned project operations do not need them.

For Copilot coding agent setup, copy `.github/workflows/copilot-setup-steps.yml`, `.github/agents/maintainer.agent.md`, and `.github/copilot-instructions.md` to the target repository's default branch. Set the public release repository as the repository variable `KIT_RELEASE_REPOSITORY=owner/name` in Settings → Secrets and variables → Actions → Variables; do not make it a secret. The workflow downloads and verifies the pinned CLI release. It does not install Go, and no Go compiler is required on the Copilot runner. The files are free; cloud sessions use the assigning user's Copilot credits, and Copilot PRs still need human approval and the usual independent review and required checks.

## 1. Inspect, then ask only what code cannot answer

Inspect silently (never read `.env*` or `~/.claude.json`):
- Languages, package managers, and install/build/lint/format/typecheck/test commands.
- Default branch, CI workflows, deploy triggers, active agent clients, and the last 10 merged PRs.
- Ignored secret files via `git ls-files --others --ignored --exclude-standard --directory` (add read-deny rules; use fake placeholders in tests).

Ask the owner at most 3 questions, one at a time, each with your recommended answer:
1. What is the worst defect this project could ship?
2. What must never be read, deleted, or triggered (including merge-triggered deploys)?
3. Which agent mistakes have already recurred twice?

Edge cases:
- **Empty repo**: agree on scope/language, commit a minimal runnable slice with 1 real test first.
- **Existing setup**: list what to keep, replace, or delete. Drop rules that restate code, fix obsolete bugs, or block reversible work. Convert enforceable prose rules into deny rules, hooks, or checks.
- **Protected paths**: if existing rules forbid editing `scripts/`, `.githooks/`, `.github/`, or agent config dirs, request one-time approval with that exact list before editing.

## 2. Copy baseline files and merge client configs

```sh
mkdir -p scripts .github/ISSUE_TEMPLATE .github/workflows .github/agents
for f in limit stop.sh agent land.sh upkeep.sh resolve-cli.sh; do cp -p <kit>/scripts/$f scripts/; done
cp -Rp <kit>/.githooks <kit>/.agents .
cp -p <kit>/.github/PULL_REQUEST_TEMPLATE.md .github/\ncp -p <kit>/.github/workflows/copilot-setup-steps.yml .github/workflows/\ncp -p <kit>/.github/agents/maintainer.agent.md .github/agents/\ncp -p <kit>/.github/copilot-instructions.md .github/
for f in task bug epic; do cp -p <kit>/.github/ISSUE_TEMPLATE/$f.yml .github/ISSUE_TEMPLATE/; done
git remote set-head origin -a   # if a remote exists
```

Merge client configs only for agents the project uses (keep existing `env`/settings; remove overly broad allow rules like `Bash(git push *)`; apply deny rules last and report any removed lines):

| Client | Copy / Merge | One-time note |
| --- | --- | --- |
| Claude Code | `.claude/settings.json`, `CLAUDE.md` (`@AGENTS.md`) | Move any existing `CLAUDE.md` rules into `AGENTS.md` |
| Codex | `.codex/` | Owner approves hooks once with `/hooks` |
| Gemini CLI | `.gemini/settings.json` | Launch with `--sandbox` |
| Grok Build | `.claude/settings.json` | No built-in sandbox; `--always-approve -p` for unattended runs |
| opencode (v2) | `opencode.json` | Run via `opencode run --standalone`; optional retry plugin, no sandbox |

For OpenCode retries, review [the plugin](opencode-stop.js) and copy it to
`.opencode/plugins/stop.js` in the project. Preserve any existing plugin there.
OpenCode automatically runs project plugins. Only enable this in trusted projects.
Tested with 2.7.0. The plugin uses the experimental idle hook to send check failures
back up to three times. Remove the copied file to disable it. Install the pre-push
hook separately. The plugin does not install it.

Add irreversible project commands from step 1 (e.g. deploys) to Claude deny rules, Codex rules, and `opencode.json`. Add `.env`, `.env.*`, and `!.env.example` to `.gitignore`. If the repo already uses `core.hooksPath` or Husky, integrate `.githooks/pre-push` there and remove `SessionStart` hooks from client configs.

Add these lines to `.gitattributes`. Git on Windows can check files out with CRLF, and `sh` stops at that, also in WSL2:

```
.githooks/* text eol=lf
scripts/*.sh text eol=lf
scripts/limit text eol=lf
scripts/agent text eol=lf
```

## 3. Write project-specific gates

- **`scripts/check.sh`** (only language-aware script): runs build, format, lint, typecheck, and tests in a fresh clone (<2 min), printing failing steps and fixes. Fails if any step or tool is missing, if zero tests pass (parsed from runner output), or if tracked/new files contain a key. In a pinned project, wrap hang-prone commands with `"$LEFTLANE_CLI" limit <seconds> ...`.
- **`scripts/try.sh`**: starts the real program/service (or small library consumer) in a temp dir on a free port, verifies one happy path and one rejected invalid input, cleans up, and uses no live data or external services.
- **CLIs over MCP**: remove unused MCP servers; document each kept server in `AGENTS.md` (`MCP server \`name\`: purpose`).
- **Second look**. Confirm whether to enable `.agents/review.md`. Omit it if declined. The same agent command runs reviews unless the operator sets `REVIEW_AGENT`. A second invocation does not provide independent approval.
- **`.github/workflows/check.yml`**. Adapt [check.yml](../.github/workflows/check.yml) to the target toolchain. Omit the kit's `setup-go` step unless the project needs Go. Job `check` runs `scripts/check.sh` and `scripts/try.sh` on PRs and default branch. Read-only permissions, timeout, SHA-pinned actions, no `if:` or `continue-on-error`. Leave GitHub auto-merge off when using `scripts/upkeep.sh`.
- **`.github/CODEOWNERS`**: multi-person teams only (protects `/scripts/`, `/.github/`, `/.githooks/`, `/.agents/`, agent config dirs, `opencode.json`, `AGENTS.md`, `CLAUDE.md`). Omit for solo repos.
- **`.github/dependabot.yml`**: base on [dependabot.yml](../.github/dependabot.yml); monthly grouped updates per package manager plus `github-actions`.
- **`AGENTS.md`**: max 30 lines, no directory trees, no generic coding advice. Include only one runnable `sh` block (install, check, single test), step 1 constraints, and non-derivable project rules.

## 4. Prove with fault injection

Write two patches outside the repo: `no-tests.patch` (disables all tests) and `fault.patch` (plants a wrong result, ideally the worst defect from step 1). Snapshot hashes, commit, and verify:

```sh
sh <kit>/snapshot.sh .
git add -A && git commit -m "Set up Leftlane"
sh <kit>/verify.sh --tool <test-runner> . /path/to/no-tests.patch /path/to/fault.patch
```

Fix every `blocked` line until `verify.sh` exits `0`. Never weaken `verify.sh`.

## 5. Hand over

Show the owner the `verify.sh` output and untested gaps. Publish a PR only when authorized. Keep private information out of public reports. After merge, walk through every `your turn` step with the owner (GitHub branch ruleset, Dependabot alerts, optional upkeep schedule) and change GitHub settings or cron only after explicit approval. Re-run `verify.sh` afterward.

## Tickets

Create issues with the `task`, `bug`, or `epic` forms and run `sh scripts/upkeep.sh ticket` to process the oldest eligible owner-authored issue (see [architecture.md](architecture.md) for the full review and merge loop):

```mermaid
flowchart LR
    F["Task or bug"] --> A["Agent works"]
    E["Epic"] -->|"Splits into"| S["Ordered sub-issues"] --> A
    A -->|"Needs owner"| Q["Question comment"] -->|"Owner replies"| A
    A -->|"Checks green"| D["Draft PR"] -->|"Human merges"| M["Closed"]
```

Epics stay open until closed manually. Remove `blocked_by` links to allow sub-tasks to run in parallel.

## Optional offline CLI package

This rehearsal leaves the installed hooks and setup defaults unchanged. Build on a trusted host for the same OS and architecture as the destination. The commands below use Linux/amd64. Only the build host needs Go.

```sh
work=$(mktemp -d) || exit 1
GOPROXY=off CGO_ENABLED=0 go build -trimpath -o "$work/leftlane" ./cmd/leftlane || exit 1
version=$(cat VERSION)
test "$("$work/leftlane" version)" = "$version" || exit 1
package=$("$work/leftlane" dist stage "$work") || exit 1
printf '%s\n' "$package"
```

Transfer the package directory offline. Deliver its single-line `SHA256SUMS` separately through a trusted channel and retain it with the version. An attacker who can replace both the executable and the trusted checksum can substitute a build. Keep the package, pins and store private and outside the checkout. Use a filesystem that supports hard links.

On the destination, set `package`, `pin` and `store` to absolute paths for the package, trusted checksum file and an empty private directory. Set `version` to the approved version. Verify before the first execution.

```sh
name="leftlane-$version-linux-amd64"
installer="$package/$name"
test -s "$pin" && test -f "$installer" && test ! -L "$installer" || exit 1
(cd "$package" && sha256sum "$name" | cmp - "$pin") || exit 1
installed=$("$installer" dist install "$package" "$store" "$version" "$pin") || exit 1
selected=$("$installer" dist resolve "$store" "$version" "$pin") || exit 1
test "$selected" = "$installed" && "$selected" version
```

The resolver returns an absolute path and never searches PATH. Keep a verified installer or another trusted CLI for future lookups. Keep the store protected from concurrent modification between verification and execution. See [rollback](upgrade.md#offline-cli-rollback) before switching versions.

### Use the package for a new project

After the owner approves the baseline in section 2, use the verified CLI to copy missing defaults into an existing project directory. Keep the matching kit available. The project needs Git and the installed tools from section 1. No Go compiler is needed on its PATH.

```sh
export LEFTLANE_RESOLVER="$installer" LEFTLANE_STORE="$store" LEFTLANE_PIN="$pin"
"$selected" setup --kit "$kit" "$project"
```

Use absolute paths to the independently verified resolver, private store, trusted manifest and kit. Setup leaves existing files alone, records the kit hashes in `.agents/installed` and refuses to replace an existing installation. Merge client settings, create project checks and configure hooks as described above. Run `sh "$kit/snapshot.sh" "$project"` after those choices. For existing installations use [update and rollback](upgrade.md).

### Pin the packaged hooks

In a trusted project with the copied stop and pre-push hooks, use the same
verified paths and version as above. The pin belongs to the local Git directory.
The command refuses to overwrite an existing pin.

```sh
(
  cd "$project" || exit 1
  file=$(git rev-parse --git-path agent-cli) || exit 1
  set -C
  printf '%s\n' "$LEFTLANE_RESOLVER" "$LEFTLANE_STORE" "$version" "$LEFTLANE_PIN" >"$file"
)
```

The packaged hooks use sh, dirname, Git, the resolver, the installed CLI and
whatever the project check runs. A broken pin blocks pushes. `scripts/land.sh`
and `scripts/upkeep.sh` resolve the same pin automatically. Set
`LAND_CLI="$selected"` or `UPKEEP_CLI="$selected"` to select the verified executable directly. Test with
`echo '{}' | sh scripts/stop.sh` from the project root and inspect the response.
Pinned runtime executables are sh, Git, the resolver and the verified CLI;
live ticket, upkeep and land operations also use authenticated `gh`, the
project's own check tools and its selected agent client. A broken pin or an
invalid explicit CLI paths stop with an error before the operation starts.
Unpinned projects retain the compatibility shell hooks and need Perl for those
legacy paths. Pinned land and upkeep runs use the verified CLI for deadlines,
budget accounting, receipts, ticket context, recovery paths, review findings
and final PR validation. Set `REQUIRE_APPROVAL=1` to require approval at the
final read. The GitHub CLI still needs its own authentication for live jobs.

Use the absolute, verified executable returned by `dist resolve` for jobs:

```sh
UPKEEP_CLI="$selected" sh scripts/upkeep.sh runs
```

The verified project pin supplies this executable automatically on later
invocations. The shell coordinates the job while Go handles the installed
runtime helpers. The test-only suite still uses Go, Perl and jq on the build
host.
