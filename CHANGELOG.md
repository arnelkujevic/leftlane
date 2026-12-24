# Changelog

What changes for people who use Leftlane, newest first. Versions follow [Semantic Versioning](https://semver.org). Before 1.0, a new minor version may change what the setup copies.

## 0.1.0, 2026-12-24

The first public version.

- Setup by an agent in any project, new or existing: one check, stop hook, push hook, `AGENTS.md`, CI, Dependabot and an issue form.
- The setup writes the version and what it installed to `.agents/installed`, so that a later version can tell the difference. The update itself does not exist yet.
- `verify.sh` tries every part and says **clear**, **blocked** or **your turn**.
- Claude Code, Codex, Gemini CLI, Grok Build and opencode, tested with the real programs. [ECOSYSTEM.md](ECOSYSTEM.md) says what each can do.
- `scripts/land.sh` merges pull requests one after another. `scripts/upkeep.sh` does a cleanup or works on a ticket.
