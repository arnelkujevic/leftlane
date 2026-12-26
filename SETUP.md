# Set up a project

Instructions for the agent, whichever one you are. "I" is the person you work for. You do the work, I answer three questions and turn on what only I can. Work on a branch in my project. `<kit>` is your clone of this repository, outside my project. Keep what works there, and stop if there are uncommitted changes that are not yours.

## 1. Look, then ask

Find out yourself: the languages and package managers, the commands for install, test, format, lint and types, the default branch, the CI, how it is deployed, which agents I use, what the last ten merged pull requests changed. Leave `.env` files and `~/.claude.json` closed. `git ls-files --others --ignored --exclude-standard --directory` shows other secret files, which need a deny rule for reading. Use fake values in tests.

Then ask me what the files do not answer, one question at a time, each with your best guess:

- What is the worst thing this project could do wrong?
- What must never be read, deleted or started? Can a merge start a deploy?
- Which mistakes did I have to correct twice?

An empty project: ask what it will be, suggest a language, and build the smallest version that runs, with one real test. Commit that first.

If there is a setup already, show me what you would keep, replace and delete. Old rules go when they repeat what the code shows, fix a mistake that no longer happens, or block something that can be undone. A ban somebody set on purpose stays. Each old line with never, always, must or don't becomes a deny rule, a hook or a check, or it goes.

If the project forbids agents to edit `scripts/`, `.githooks/`, `.github/` or the folders of the agents, ask me once, with that list, if you may do it for this setup. Without my yes, change nothing there and stop.

## 2. Copy

**Decide on review before copying.** Ask whether I want an automated second look. Upkeep uses the writer's agent command and worktree. The instruction to leave files alone is voluntary. Each successful repair triggers another review, up to two repairs. Each call can cost tokens.

Inspect the destination paths first. The commands below assume new files. For existing files, compare and merge the approved changes individually. Never replace a project policy with the kit's defaults.

```sh
mkdir -p scripts .agents .github/ISSUE_TEMPLATE .github/workflows
for f in limit stop.sh agent land.sh upkeep.sh; do cp -p <kit>/scripts/$f scripts/; done
cp -Rp <kit>/.githooks .
cp -p <kit>/.agents/cleanup.md <kit>/.agents/ticket.md .agents/
cp -p <kit>/.github/PULL_REQUEST_TEMPLATE.md .github/
for f in task bug epic; do cp -p <kit>/.github/ISSUE_TEMPLATE/$f.yml .github/ISSUE_TEMPLATE/; done
git remote set-head origin -a   # if there is a remote: the hooks protect its default branch
```

Only if I opt in and the path is absent, copy `<kit>/.agents/review.md` to `.agents/review.md`. Preserve any existing review file. If I decline or require isolation, arrange manual review. In that case, if the default branch already enables automated review, wait for an approved change to disable it there before running upkeep.

Then for the agents I use, merged into what is there. Keep every setting that exists, such as `env`. Broad old allow rules such as `Bash(git push *)` go, because they let a forced push through without asking. Add the deny rules last, in one edit, so that they do not block the setup. If one has to go, show me each line you removed:

| Agent | Copy | Also |
|---|---|---|
| Claude Code | `.claude/settings.json` | `CLAUDE.md` with the one line `@AGENTS.md`. Move what was in it to `AGENTS.md` |
| Codex | `.codex/` | |
| Gemini CLI | `.gemini/settings.json` | |
| Grok Build | the files of Claude Code, it reads them | Trust the folder. Without my supervision: `grok --always-approve -p`, the deny list still holds |
| opencode 1.19.6 and 2.6.7 | `opencode.json` | Use `opencode run --standalone` with version 2. Both read `AGENTS.md`, ran commands and committed without asking, and refused `git reset --hard` and `git push --force`. The shared server in version 2 and writes outside the project were not tested. Nothing sends it back on a red check, so `verify.sh` stays red if it is the only agent |

Confirm the actual permissions of each client before unattended work. Grok Build and opencode get no sandbox from this setup. Test filesystem and network restrictions separately. If isolation is required and unverified, stop before running project code. Add what I named in section 1, such as a deploy, to the deny list of Claude, the rules of Codex and `opencode.json`. Bash deny rules match command text only, so start agents from the repo root, keep personal keys (`~/.ssh/**`, `~/.aws/**`) in personal settings, and give tokens minimal scope.

If the project has git hooks already (`git config core.hooksPath`, husky), add the lines of `pre-push` to its own hook and take `SessionStart` out of the agent files.

`.gitignore` gets `.env`, `.env.*` and `!.env.example`.

## 3. Write

**`scripts/check.sh`** is the only file that knows the language. It runs the tests, and format, lint and types if the project has tools for them. It works in a fresh clone, runs every step, and ends with a list of what failed and how to fix it. Aim for under two minutes. It is red when

- a step fails or its tool is missing
- no test passed. Count them in the output: many runners exit 0 without a single test
- a tracked or new file holds a key

Put `perl scripts/limit <seconds>` in front of a step that could hang. The stop hook ends the whole check after 300 seconds. If it honestly needs longer, raise `limit` in `scripts/stop.sh` and keep it below the timeout in the agent's file.

**`scripts/try.sh`** uses the project like a user: it starts the real program, does the most important thing once, shows the answer, stops what it started and fails if the answer is wrong. Then it does one thing that has to be refused, such as a wrong input, and fails if it goes through. For a library, a small program that uses it. It finds its tools the way `scripts/check.sh` does, because my shell may not have the PATH of yours. No real data, nothing outside. It uses a free port and a temporary folder, so that two copies can run at once. For a change that should make something faster, measure before and after with the same input.

**Tools:** a command line program such as `gh` before an MCP server, because a server can cost tokens in every session. Take out servers nobody needs. For each that stays, a line in `AGENTS.md` such as "MCP server `name`: what it is for".

**`.github/workflows/check.yml`** installs the tools and runs `sh scripts/check.sh` and `sh scripts/try.sh` on pull requests and on the default branch, in a job called `check`. Read-only, with a timeout, actions pinned to a commit, no `if:`, because a skipped job counts as passed. Start from [the one here](.github/workflows/check.yml). Deploy keys belong in a GitHub environment that only the default branch can use. And leave GitHub auto-merge off if I use `scripts/upkeep.sh`.

**`.github/CODEOWNERS`**, only if a second person can approve pull requests. It names who has to approve a change to what decides what passes: `/scripts/`, `/.github/`, `/.githooks/`, `/.agents/`, the folders of the agents, `opencode.json`, `AGENTS.md` and `CLAUDE.md`. If I work alone, leave it out: GitHub lets nobody approve their own pull request, and yours are opened with my account. Then the stop hook names such a change, `scripts/land.sh` does not merge it, and I have to look at it myself.

**`.github/dependabot.yml`** with every package manager you found and `github-actions`, monthly, grouped into one pull request each. Start from [the one here](.github/dependabot.yml).

**`AGENTS.md`**, at most 30 lines, only what `README.md` and the code do not say: one `sh` block with the non-standard commands for install, check and a single test, my section 1 answers, and each kept rule with a brief reason. Only commands that end and work in a fresh clone go into the block. Do not add a folder tree, generic coding advice, or tools the agent does not need.

## 4. Prove

Write patches that plant mistakes, and keep them outside the project. The first one switches off every test. The others give a wrong result, one of them the worst thing I named.

`sh <kit>/snapshot.sh .` writes the version and what was installed to `.agents/installed`, so that `sh <kit>/update.sh .` of a later version replaces only what I did not change. Commit, then:

```sh
sh <kit>/verify.sh --tool <program that runs the tests> . no-tests.patch fault.patch
```

It tries each part. Correct what is `blocked` until nothing is. Below each red check has to be the reason you expected. If a mistake gets through, add the missing test. Do not change `verify.sh`. If it is wrong about this project, say why.

## 5. Hand over

Open a pull request with the last output of `verify.sh`, unchanged, and what you did not test. I merge it.

Then go through each line that says `your turn` with me. Give me the exact step, or offer to do it: the protection of the default branch, Dependabot, the schedule for the cleanup. Change a setting on GitHub or a schedule only after my yes. When I am done, run `verify.sh` again and show me what is left.

## Tickets

I write a ticket with one of the three forms: task, bug or epic. `sh scripts/upkeep.sh ticket` does the oldest one that is mine and waits for nothing. Show me this once:

```mermaid
flowchart LR
    F[Task or bug] --> A[Agent works]
    E[Epic] -->|agent splits it| S[Sub-issues, one after the other] --> A
    A -->|needs me| Q[Question: as a comment] -->|I answer| A
    A -->|check is green| D[Draft pull request] -->|I merge| M[Ticket closed]
```

An epic stays open until I close it. To let two of its tasks run side by side, remove "blocked by" from the second.
