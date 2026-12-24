# Disclaimer

**No warranty.** Leftlane is free software under the [MIT license](LICENSE), provided as it is, without warranty of any kind. The license text is what counts. This page says in plain words what that means for you.

**It changes your project.** Your agent adds and edits files, installs git hooks on your machine, and opens a pull request. Read that pull request before you merge it. Settings on GitHub and schedules are changed only after you say yes.

**It lets agents run commands.** The setup allows an agent to work inside your project without asking each time. The locks and the sandbox lower the risk. They do not remove it. Keep backups, keep production keys away from the machine an agent works on, and don't use it where a mistake could hurt somebody.

**It runs code.** The check and `verify.sh` run the code of the project they are pointed at.

**A green check is not a guarantee.** It means that the tests in your project passed, no more. You remain responsible for what you merge and ship.

**Costs are yours.** Agents use your account and your limits, also when `scripts/upkeep.sh` runs on a schedule. So do CI minutes. For each change, `scripts/upkeep.sh` also starts a second agent that reviews it.

**What an agent sends to its provider** is between you and that provider. Check that you may share the code before you point an agent at it.

**Not affiliated.** Leftlane is an independent project. It is not made, sponsored or endorsed by the makers of the agents and services it works with. Claude Code, Codex, Gemini, opencode, Grok Build, Cursor, GitHub, Dependabot and other names belong to their owners, and are used here only to say what works with what.
