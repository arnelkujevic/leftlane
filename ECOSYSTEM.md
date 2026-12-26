# Ecosystem

What Leftlane works with, and how far that has been tried, as of 24 December 2026.

## Agents

"Yes" means that we saw the real program do it in a test on Linux.

| Agent | Version | Reads `AGENTS.md` | Sent back on red, hears why | Works and commits without asking | Cannot write outside the project | `git reset --hard` refused |
|:--|:--|:-:|:-:|:-:|:-:|:-:|
| Claude Code | 2.1.358 | yes | yes | yes | yes | yes |
| Codex | 0.180.0 | yes | yes | yes | yes | yes |
| Gemini CLI | 0.74.1 | yes | yes | not tested | not tested | not possible |
| opencode | 1.19.6 | yes | no | yes | no sandbox | yes |
| opencode | 2.6.7 with `--standalone` | yes | no | yes | no sandbox | yes |
| Grok Build, formerly Cursor | 1.0.116 | yes | yes | only with `--always-approve` | no sandbox | yes |

What you do once:

- **Claude Code:** trust the folder.
- **Codex:** trust the folder, and approve the hooks with `/hooks`. Until then Codex skips them without saying so. Its rules see only how a command starts, so they miss `git push origin main --force` and `gh api <path> -X PUT`.
- **Gemini CLI:** trust the folder, and start it with `--sandbox`. A project cannot give it rules about commands.
- **Grok Build:** it uses the files of Claude Code. Start it with `--always-approve` if it should not ask.
- **opencode:** both versions refused `git push --force`. We tested version 2 with `opencode run --standalone` so it reads its own configuration. The shared server and writes outside the project were not tested. Neither version is sent back when tests fail. The push guard and the check on GitHub still hold, but the report stays blocked if it is your only agent.

`sh agents.test.sh` starts the real programs with a model that is made up, so it costs nothing. GitHub runs it every Monday with the newest versions.

An agent that is not in this table still meets the push hook and the check on GitHub, and most read `AGENTS.md`.

## Languages

Any language with a command that runs its tests. Only `scripts/check.sh` knows which one it is, and the agent writes that file for your project.

| Language | State |
|:--|:--|
| Rust | tested with a small project when the scripts change, and tried on a copy of [hexyl](https://github.com/sharkdp/hexyl) |
| JavaScript | tested with a small Node project on every change |
| Python | tried once, starting from an empty project |
| Everything else | should work, not tried. If it does not, [tell us](CONTRIBUTING.md) |

## Systems and sandboxes

| System | State |
|:--|:--|
| Linux | tested. The sandbox of Claude Code needs `bubblewrap` and `socat`, and AppArmor on Ubuntu can stop it |
| macOS | one setup, with opencode and a Rust project. The other agents are not tested there |
| Windows | only through WSL2, not tested |

Sandbox support depends on the client and host. Verification checks settings and selected prerequisites. Test filesystem and network restrictions separately in the actual runner. See [the team guide](TEAM.md#separate-trust-boundaries).

## Optional companions

Leftlane does not install these tools, and we have not tested them with it.

- [ast-grep](https://github.com/ast-grep/ast-grep) searches and rewrites code by its syntax. An agent can use it to find every call of a function without matching comments or text.
- [lean-ctx](https://github.com/yvgude/lean-ctx) sits between an agent and the files it reads, and selects what the agent gets to see.

## GitHub

| Feature | What it is used for |
|:--|:--|
| Actions | the check runs on every pull request, read-only, with pinned actions |
| Rulesets | [ruleset.json](ruleset.json) protects the default branch: only through a pull request with a green check. Private repositories need a paid plan |
| Dependabot | security updates, and one grouped pull request a month for each package manager |
| Issues | forms for tasks, bugs and epics, which `scripts/upkeep.sh ticket` works through, the oldest first. Tested only against a GitHub that is made up |

GitLab and others: the hooks and the check work, because they are plain git and shell. The parts in this section do not.
