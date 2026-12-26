<div align="center">

<img src="assets/banner.svg" alt="Leftlane" width="100%">

Sets up a repo for AI coding agents and tests the setup.

<p>
<a href="../../actions/workflows/check.yml"><img src="../../actions/workflows/check.yml/badge.svg" alt="check"></a>
<a href="../../actions/workflows/agents.yml"><img src="../../actions/workflows/agents.yml/badge.svg" alt="agents"></a>
<a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="license: MIT"></a>
</p>

[Start](#start) · [How it works](#how-it-works) · [What you get](#what-you-get) · [Ecosystem](ECOSYSTEM.md) · [Vision](VISION.md) · [Limits](#limits) · [Security](SECURITY.md) · [Contributing](CONTRIBUTING.md) · [Changelog](CHANGELOG.md)

</div>

AI coding agents tell you "done" while the tests fail. They push to `main`, and they commit API keys. Or they stop every minute to ask if they may run a command.

Claude Code, Codex and the others have settings and hooks against this. Each one has its own format, and you find out that a hook is broken when it lets something through. Leftlane sets them up for your repo and then tests them.

| What your agent does | What happens after the setup |
|:--|:--|
| It says "done" and the tests fail. | It gets the error and has to continue. |
| It pushes to `main`. | The push is refused. |
| It pushes a commit with an API key. | The push is refused, even if a later commit removed the key. |
| It wants to run a command in your project. | The command runs in a sandbox and nobody asks you. |
| It runs `git reset --hard`. | The command is refused. |

Claude Code and Codex do all five. The others do some of them, see [Ecosystem](#ecosystem).

## Start

Open your project in your agent and paste this:

```text
Clone github.com/arnelkujevic/leftlane into a temporary folder
and follow its SETUP.md for this project.
```

1. The agent finds out how your project is built and tested, and asks you three questions.
2. It sets everything up on a branch and runs `verify.sh`, which tests the setup.
3. You get a pull request. Nothing changes on `main` until you merge it.

It is made for any language, and for new and existing projects. You need `git`, `perl`, `jq` and a POSIX shell, on Windows through WSL2. Read the [disclaimer](DISCLAIMER.md) before you use it on something that matters.

Later, `sh <kit>/update.sh .` in your project brings the files you have not changed up to a new version. `<kit>` is a fresh clone of this repository.

If you have a question about Leftlane, click the Copilot icon at the top right of this page on GitHub and ask. You need a GitHub account with Copilot, and the free plan is enough.

## How it works

```mermaid
flowchart TD
  subgraph setup [Once, for the setup]
    look[Your agent looks at the project] --> build[It sets everything up on a branch]
    build --> verify[verify.sh tests every part]
    verify -->|blocked| build
    verify -->|clear or your turn| first[You merge the setup]
  end
  subgraph daily [For every change]
    work[Your agent works and says done] --> check[The check runs]
    check -->|red, up to 3 times| work
    check -->|green| pr[The change becomes a pull request]
    pr --> ci[GitHub runs the same check]
    ci -->|green| merge[You merge]
  end
```

opencode is not sent back when the check is red. The check on GitHub still runs.

## What you get

- `scripts/check.sh` runs your build, linter and tests. You, your agents and GitHub all use this one command.
- `scripts/try.sh` uses your program the way a user would, because green tests alone do not show that it works.
- A stop hook runs both when an agent says it is finished. If one is red, the agent gets the error and continues. After three tries it has to tell you that it is still red.
- A push hook refuses pushes to `main` and pushes that contain a key in any commit.
- The agent's own settings allow commands inside the project and refuse the ones that delete uncommitted work.
- A short `AGENTS.md` lists the commands of your project. Your agent ran each of them in a fresh clone first.
- On GitHub you get CI, Dependabot, forms for tasks, bugs and epics, and rules for `main`. You turn the rules on with one command.
- `sh scripts/land.sh 41 42` merges finished pull requests one after another, and your agent solves the conflicts.
- `sh scripts/upkeep.sh ticket` turns your oldest open issue into a draft pull request, and an epic into smaller issues. If one of its pull requests is red, or you wrote a review on it, it works on that first.
- Before `upkeep.sh` opens a pull request, a second agent reviews the change. This costs tokens each time. Delete `.agents/review.md` to turn it off.

## How it tests itself

`verify.sh` does the things an agent should not get away with. It says "done" with failing tests, pushes to `main`, puts a key into an old commit and turns off your tests. Then it prints one line for each attempt:

- `clear` means the setup caught it.
- `blocked` means the setup did not catch it yet, and your agent has to fix that.
- `your turn` means only you can do this step, and the line says how.

These lines are from a run on a small project. We left the push hook out on purpose:

<p>
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/run-dark.svg">
  <img src="assets/run-light.svg" alt="Seven lines of output. Four are clear. Blocked: push to main went through, and push with a key in an older commit went through. Your turn: trust the folder in Gemini." width="100%">
</picture>
</p>

## Ecosystem

| Agent | Reads `AGENTS.md` | Sent back when tests fail | Works without asking, in a sandbox |
|:--|:-:|:-:|:-:|
| Claude Code | yes | yes | yes |
| Codex | yes | yes | yes |
| Gemini CLI | yes | yes | not tested |
| opencode | yes | no | no sandbox |
| Grok Build, formerly Cursor | yes | yes | no sandbox |

"Yes" means that we saw the real program do it in a test on Linux. We have run the setup with Rust, JavaScript and Python. Other languages should work if one command runs their tests. More on languages, systems, sandboxes and GitHub is in [ECOSYSTEM.md](ECOSYSTEM.md).

## Vision

An agent should be free to do anything you can undo. It should be stopped only where you would lose something for good, for example uncommitted work or a leaked key. [VISION.md](VISION.md) says what follows from that.

## Limits

- An agent with a shell can get around hooks if it tries to. Only a protected `main` on GitHub holds then, and for private repositories that needs a paid plan.
- An agent can change the check itself. The stop hook names that and `land.sh` does not merge it, but GitHub does, unless a second person has to approve it. If you work alone, you have to look.
- On Linux, Claude Code needs `bubblewrap` and `socat` for its sandbox. Without them it runs without a sandbox, and `verify.sh` tells you.
- `land.sh` and `upkeep.sh` run code and an agent on your machine, with your account and a time limit. We have tested them only with a simulated GitHub and a simulated agent.
- On macOS, the setup and `verify.sh` ran once, with opencode and a Rust project. A review afterwards found three faults that the agent had not reported. Not tested there: the sandbox and hooks of Claude Code in a real session, a whole setup with Codex, Gemini CLI and Grok Build.
- We have not measured if agents write better code with this setup.

## More

| File | What it says |
|:--|:--|
| [ARCHITECTURE.md](ARCHITECTURE.md) | five-layer architecture and verification model |
| [SETUP.md](SETUP.md) | what your agent follows |
| [OPERATE.md](OPERATE.md) | who does what in a pilot with unattended runs, and how to stop them |
| [SUPPORT.md](SUPPORT.md) | where to ask |
| [CONTRIBUTING.md](CONTRIBUTING.md), [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) | how to take part |
| [SECURITY.md](SECURITY.md), [DISCLAIMER.md](DISCLAIMER.md) | what you let in, and what nobody promises |
| [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) | third-party notices and licenses |

Made by [Arnel Kujevic](https://github.com/arnelkujevic). [MIT license](LICENSE), without warranty. Independent, and not affiliated with the makers of the agents it works with.
