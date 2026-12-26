## Change

What could a user observe before and after? Link the issue and name anything deliberately left out.

## Evidence

- Reproduction or failing test before the fix
- Commands and results after the change, including the user path
- Untested paths, environment limits and unresolved findings

## Rollout

Which permissions, data or checks change? Give a rollback step and say how to verify it.

- [ ] `sh scripts/check.sh` is green.
- [ ] I saw the regression test fail before the fix, or explained why it does not apply.
- [ ] I read the full diff, including changes written by an agent.
