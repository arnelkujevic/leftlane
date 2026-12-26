# Leftlane

Sets up any project for coding agents, and tries every part to see if it works.

Docs: [ARCHITECTURE.md](ARCHITECTURE.md), [VISION.md](VISION.md), [SETUP.md](SETUP.md), [ECOSYSTEM.md](ECOSYSTEM.md).

```sh
sh scripts/check.sh
sh stop.test.sh
```

- After a change to the stop hook or an agent's config: `sh agents.test.sh` (needs all five agent CLIs installed; each reads its settings differently).
- A new line in `verify.sh` needs a planted mistake in `verify.test.sh` that it finds.
- What the setup promises is tried by `verify.sh` or a test; if it cannot be, the text says so.
