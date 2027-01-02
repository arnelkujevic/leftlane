# Contributing

Bug reports with reproduction steps (`verify.sh` output, language/toolchain, expected vs. actual behavior) and real-world compatibility reports for untested entries in [docs/ecosystem.md](../docs/ecosystem.md) are welcome via <a href="../../issues/new/choose">GitHub Issues</a>.

## Development workflow

To test the kit itself, install the Go toolchain specified in [go.mod](../go.mod) or a compatible newer version, plus Git, a POSIX shell, Perl, jq and Node.js for the verifier fixture. The repository gate runs `go test ./...` and builds the CLI with the module proxy disabled. Use `go run ./cmd/leftlane help` for the CLI's current command surface. Installed projects use shell entry points; pinned project operations need no Go compiler.

1. Add a regression test that fails before your fix.
2. Run the full gate: `sh scripts/check.sh` (runs all static lints and `tests/*.test.sh` except `tests/agents.test.sh`).
3. If you modified `scripts/stop.sh`, `scripts/limit`, or any client config, also run `sh tests/agents.test.sh`.
4. If you modified `.agents/*.md` prompts, verify prompt budgets and offline replay:
   - `sh tests/upkeep.test.sh | grep -E '^(prompt|WRONG) '`
   - `sh tests/replay.test.sh`
   - `go test ./acceptance -run '^Test(TicketPrompt|UnrelatedRepositoryNotes|ProjectAgentInstructions)' -count=1`

## Design rules

- Every new lint or check must catch a real failure mode. Every new deny rule must protect against an irreversible action. Prefer deleting or simplifying over adding layers.
- Keep `AGENTS.md`, `CLAUDE.md` and `.agents/*.md` concise. `acceptance/context_test.go` measures what the ticket script sends. Clients can load additional files on their own. Read one section of a guide with the following command.

```sh
awk -v h='## Tickets' '$0 == h {on = found = 1; print; next} /^## / {on = 0} on; END {exit !found}' docs/setup.md
```

Contributions are licensed under the [MIT License](../LICENSE) and subject to the [Code of Conduct](CODE_OF_CONDUCT.md).
