<div align="center">

<img src="assets/banner.svg" alt="Leftlane" width="60%">

**Give your coding agent a definition of done it can run.**

[Try it locally](#try-it-locally) · [Set up a repository](#set-up-a-repository) · [Run a ticket](#run-a-ticket) · [Compatibility](docs/ecosystem.md)

</div>

Leftlane connects your coding agent to your project's tests, a smoke test and GitHub pull requests. You choose the outcome and the checks. The agent chooses how to implement the change.

Say a ticket asks for a fix to a rounding error. Write a test for the exact amount and run the real program with the input that failed. Leftlane feeds failed checks back to the agent. If checks pass and the reviewer fails, the draft can still open with a warning. You can see what needs attention before merging.

## Try it locally

From a clean Leftlane checkout, run the offline drill with a POSIX shell, Git, Perl and jq. Use Linux or a compatible Unix environment with standard process tools.

```sh
env -i PATH="$PATH" GIT_CONFIG_NOSYSTEM=1 sh tests/drill.test.sh
```

The drill creates a temporary repository with a simulated agent and GitHub. Watch a ticket fail three times, pause for an answer and return as a draft. Then see what happens when the reviewer fails. No model account or GitHub login is needed. [Expected output](docs/operate.md#operator-drill)

## Set up a repository

Clone Leftlane outside a trusted project. Give your coding agent the [setup guide](docs/setup.md) and this request, replacing the path.

```text
Follow /path/to/leftlane/docs/setup.md on a new branch. Preserve existing
restrictions. Show the diff, the verify.sh report and untested cases.
Wait for my approval before publishing or changing GitHub settings.
```

Your project's `scripts/check.sh` runs its build, lint and tests. `scripts/try.sh` exercises a real user action and a rejected input. During setup, `verify.sh` plants faults in disposable clones to check that the controls catch them. Resolve `blocked` results and review the manual steps marked `your turn`.

Installed projects need a POSIX shell, Git, project tools and client CLIs. Live ticket, upkeep, and merge operations also need an authenticated GitHub CLI. Pinned projects do not need Go, Perl or jq; those are kit test dependencies. Unpinned compatibility hooks still need Perl.

## Run a ticket

In the configured project, use a supported agent CLI and a signed-in GitHub CLI. Replace `12` with an eligible issue you authored. This command can use model quota, post comments, push a branch and open a draft PR. It may service an existing PR first.

```sh
AGENT_BUDGET_SECONDS=900 STRICT_PATHS=1 sh scripts/upkeep.sh ticket 12
sh scripts/upkeep.sh runs
```

- **Scope.** The writer works in a separate Git worktree. Strict mode blocks publication when the final diff violates the ticket's `Do not touch` paths.
- **Cost.** The example gives agent calls a shared 15 minutes. Provider charges and subscription quotas are separate. Failed or interrupted ticket runs save eligible pre-commit edits locally (not across host filesystem loss).
- **Review.** By default the same agent command runs the second look when enabled. Configure a [separate reviewer](docs/operate.md#separate-review-command) if needed. A worktree shares the host's permissions.
- **Merge.** Check the draft, CI and required approvals. `upkeep.sh` never merges. A maintainer can start [sequential merging](docs/architecture.md#merging-reviewed-pull-requests) separately.

## Choose a guide

| I want to | Start here |
| --- | --- |
| Check support for Claude Code, Codex, Gemini CLI, Grok Build or opencode | [Compatibility](docs/ecosystem.md) |
| Understand hooks, checks, review and merge limits | [Architecture](docs/architecture.md) |
| Operate a pilot or recover an interrupted publication | [Operations](docs/operate.md) |
| Update or roll back an installation | [Upgrade](docs/upgrade.md) · [Changelog](CHANGELOG.md) |

[Security](.github/SECURITY.md) · [Contributing](.github/CONTRIBUTING.md) · [MIT license](LICENSE) · [Third-party notices](docs/third-party-notices.md)
