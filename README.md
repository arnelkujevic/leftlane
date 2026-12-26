<div align="center">

<img src="assets/banner.svg" alt="Leftlane" width="60%">

**Run the same checks in your editor, in a coding agent and on GitHub.**

[Set up a project](#start) · [Run a ticket](#one-ticket-one-loop) · [Team rollout](TEAM.md) · [Prompt snippets](SNIPPETS.md) · [Agent compatibility](ECOSYSTEM.md) · [Security](SECURITY.md)

</div>

Leftlane installs shell scripts, Git hooks and agent settings in your repository. It tests the installation by introducing failures in a disposable copy. You can see which controls caught them, which failed and which still need a person.

Use it with a trusted project. The scripts run project code with your account. **A Git worktree separates edits. It does not isolate credentials or network access.** Check [the tested versions and limits](ECOSYSTEM.md) before granting unattended access.

## Start

You need Git, Perl, jq and a POSIX shell. On Windows use WSL2. For GitHub automation you also need an authenticated GitHub CLI. Start with a clean branch in a non-production project.

1. Clone [Leftlane](https://github.com/arnelkujevic/leftlane) outside your project. Review [SETUP.md](SETUP.md) and [the scripts](https://github.com/arnelkujevic/leftlane/tree/main/scripts) at the revision you intend to use.
2. Open your project in the agent. Give it the path to that copy and this request.

   > Follow SETUP.md from the reviewed copy. Work on a branch. Preserve existing restrictions. Show me what changed, the verification report and any manual steps. Leave merging and GitHub settings to me.

3. Inspect the diff and the report. Resolve each blocked check. Assign manual steps to an owner and repeat verification after the settings change.

<details>
<summary>Example report from a project with its push hook deliberately removed</summary>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/run-dark.svg">
  <img src="assets/run-light.svg" alt="Two pushes got through. Trusting the folder in Gemini still requires a person." width="100%">
</picture>

`clear` means the probe passed. `blocked` means the setup missed a required check. `your turn` identifies work that needs a person. Keep the final output with the setup PR.

</details>

## One ticket, one loop

One agent follows a change from the first failing example to a working result. Keep the failing input, the affected code and the test output together. Bring in another reader when an independent check is worth the extra call.

```mermaid
flowchart LR
    A[Reproduce] --> B[Change one behavior]
    B --> C[Check and try]
    C -->|Failure| B
    C -->|Pass| D[Review the diff]
    D -->|Important issue| B
    D -->|Ready| E[Human merge decision]
```

| In a configured project | What happens |
| --- | --- |
| `sh scripts/check.sh` | Runs the project's checks. GitHub CI uses the same entry point. |
| `sh scripts/try.sh` | Exercises a user journey. Inspect the observed result. |
| `sh scripts/upkeep.sh ticket 12` | Requests issue 12. Repairs and outstanding owner reviews can take priority. Upkeep can open a draft PR. |
| `sh scripts/upkeep.sh runs` | Prints local history and median time. Counts runs with Important findings or retained repairs. See the draft for the report. |

For a manual change, run the first two commands yourself. For automated upkeep, [see the review limits and failure cases](TEAM.md#automated-upkeep). A human can start `sh scripts/land.sh 41 42` to **merge** selected PRs in sequence. It can ask an agent to resolve conflicts.

## What gets enforced?

| Layer | What it checks | Where it stops |
| --- | --- | --- |
| Agent settings and stop hooks | Selected commands and failing checks on supported clients | Behavior depends on client, version and sandbox. opencode has no retry hook here. |
| Git push hook | Default branch pushes and known secret patterns in outgoing history | Local hooks can be bypassed. Unknown secret formats can pass. |
| GitHub rules | Required checks and any approvals you configure | Someone must enable the rules and review bypass permissions. |

For an existing installation, run `sh <kit>/update.sh .` from your project using a reviewed copy of Leftlane as `<kit>`. Inspect preserved files and new files the updater skipped. [Repeat the pilot checks](TEAM.md#pilot-and-rollback) before rollout.

[Architecture](ARCHITECTURE.md) · [Operate](OPERATE.md) · [Design decisions](VISION.md) · [Sources](SOURCES.md) · [Changelog](CHANGELOG.md) · [Contributing](CONTRIBUTING.md) · [Support](SUPPORT.md) · [Disclaimer](DISCLAIMER.md) · [Third-party notices](THIRD_PARTY_NOTICES.md) · [MIT license](LICENSE)
