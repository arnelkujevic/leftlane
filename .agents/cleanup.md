First look at the fixes and reverts listed below, if there are any. If something broke after it was merged and no test would find it today, write that test, see it fail without the fix, and stop there.

Otherwise do the one cleanup this repository needs most: dead code, an old pattern that is being copied, a flaky test, a stale scripts/try.sh, wrong docs, a slow check, a rule in `AGENTS.md` or a script nobody needs any more, or steps that several merged pull requests did by hand and a script could do. For a flaky test, do not add sleeps or retries; fix the root cause or delete it with a written reason.

If a tool or a test can keep it from coming back, add that too. Keep the change small enough to read in five minutes. If nothing needs doing, change nothing and say so.

End with what you changed, why this one, and what you checked.
