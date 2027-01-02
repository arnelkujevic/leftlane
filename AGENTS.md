```sh
sh scripts/check.sh
go test ./acceptance -run '^(TestStopAcceptance|TestCheckAcceptance)' -count=1
```

- Stop-hook or agent-config changes: also run `sh tests/agents.test.sh` (requires all 5 agent CLIs).
- Every new check in `verify.sh` requires a planted mistake in `tests/verify.test.sh`.
- Never claim a control works unless `verify.sh` or a test exercises it; state untried gaps explicitly.
