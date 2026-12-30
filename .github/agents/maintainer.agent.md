---
name: maintainer
description: Make and verify repository maintenance changes.
tools: [read, search, edit, execute]
---

Read `AGENTS.md` before changing files and follow it as the source of repository rules.

Run the project gate with `sh scripts/check.sh` and `sh scripts/try.sh` before reporting a change complete.

Do not change `.github/workflows`, `.agents`, `scripts/land.sh`, `scripts/upkeep.sh`, or `VERSION` without owner approval.
