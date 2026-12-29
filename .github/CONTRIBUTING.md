# Contributing

Bug reports with reproduction steps (`verify.sh` output, language/toolchain, expected vs. actual behavior) and real-world compatibility reports for untested entries in [docs/ecosystem.md](../docs/ecosystem.md) are welcome via <a href="../../issues/new/choose">GitHub Issues</a>.

## Development workflow

1. Add a regression test that fails before your fix.
2. Run the full gate: `sh scripts/check.sh` (runs all static lints and `tests/*.test.sh` except `tests/agents.test.sh`).
3. If you modified `scripts/stop.sh`, `scripts/limit`, or any client config, also run `sh tests/agents.test.sh`.
4. If you modified `.agents/*.md` prompts, verify prompt budgets and offline replay:
   - `sh tests/upkeep.test.sh | grep -E '^(prompt|WRONG) '`
   - `sh tests/replay.test.sh`
   - `sh tests/context.test.sh`

## Design rules

- Every new lint or check must catch a real failure mode. Every new deny rule must protect against an irreversible action. Prefer deleting or simplifying over adding layers.
- Keep `AGENTS.md`, `CLAUDE.md`, and `.agents/*.md` concise (every session pays for them; enforced by `tests/context.test.sh`). To extract a single section from a guide without loading the whole file:

```sh
awk -v h='## Tickets' '$0 == h {on = found = 1; print; next} /^## / {on = 0} on; END {exit !found}' docs/setup.md
```

Contributions are licensed under the [MIT License](../LICENSE) and subject to the [Code of Conduct](CODE_OF_CONDUCT.md).
