# Compatibility Matrix

Choose a client by the controls you need. The table covers the tested CLI and operating system. Hosted IDE sessions can behave differently.

## Agent Clients

`yes` indicates verified behavior in automated Linux tests using the real CLI against a local mock LLM server (`sh tests/agents.test.sh`, run weekly in CI).

| Client | Reads `AGENTS.md` | Retry hook on red | Autonomous work & commit | Blocks writes outside repo | Refuses `git reset --hard` |
| --- | :---: | :---: | :---: | :---: | :---: |
| Claude Code | yes | yes | yes | yes | yes |
| Codex | yes | yes | yes | yes | yes |
| Gemini CLI | yes | yes | not tested | not tested | unsupported by client |
| opencode (2.7.0) | yes | [with plugin](setup.md) | yes | no sandbox | yes |
| Grok Build | yes | yes | `--always-approve` only | no sandbox | yes |

### One-time client setup

- **Claude Code**: trust the repository folder.
- **Codex**: trust the folder and approve hooks via `/hooks` (hooks are silently skipped until approved). Codex prefix rules inspect only command prefixes, so they do not catch `git push origin main --force` or `gh api <path> -X PUT`.
- **Gemini CLI**: trust the folder and launch with `--sandbox`. Project-level command deny rules are not supported.
- **Grok Build**: reuses `.claude/settings.json`. Pass `--always-approve` for unattended runs.
- **opencode (v2)**: run with `opencode run --standalone` so it reads project config (`opencode.json`). Refuses `git push --force` and `git reset --hard`, but has no built-in sandbox. The optional [retry plugin](opencode-stop.js) uses `experimental.idle` and `session.synthetic`. Install the push hook separately. (opencode v1 is no longer supported.)

Unlisted clients still encounter `.githooks/pre-push` and GitHub CI, and most load `AGENTS.md`.

## Languages

Adapt `scripts/check.sh` and `scripts/try.sh` to the project. Test the setup with `verify.sh` before relying on a new stack.

| Language | Status |
| --- | --- |
| JavaScript (Node) | Tested on every change (`tests/verify.test.sh`) |
| Rust | Tested in CI on script changes (`languages.yml`) and validated on a real Rust CLI |
| Python | Validated once on a fresh project |
| Other | Expected to work; report issues via [CONTRIBUTING.md](../.github/CONTRIBUTING.md) |

## Operating Systems & Sandboxes

| Platform | Status |
| --- | --- |
| Linux | Tested in CI. Claude Code sandboxing requires `bubblewrap` and `socat`; Ubuntu AppArmor profiles may block nested user namespaces |
| macOS | Tested locally (`sh scripts/check.sh`). Full live-client sandbox sessions for Codex, Gemini CLI, and Grok Build are not verified on macOS |
| Windows | Supported only via WSL2 (not tested in CI) |

Sandbox support depends on the client and host. Validate filesystem, network and credential isolation on the runner that will execute the work.

## GitHub Integration

| Feature | Role |
| --- | --- |
| Actions | Runs `scripts/check.sh` and `scripts/try.sh` on PRs with read-only permissions and SHA-pinned actions |
| Rulesets | The [template](../ruleset.json) requests PRs and a passing `check` with zero required approvals. Inspect the active server rules and configure team review separately. |
| Dependabot | Security alerts plus monthly grouped updates per ecosystem |
| Issues | `task`, `bug`, and `epic` forms consumed by `scripts/upkeep.sh ticket` (tested against an offline mock GitHub) |

GitLab and other hosts support the git hooks, `scripts/check.sh`, and agent configs, but not `scripts/upkeep.sh`, `scripts/land.sh`, or `.github/` rulesets.
