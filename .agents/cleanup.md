Check the supplied fixes and reverts first. For an escaped regression that tests miss, add a test, see it fail without the fix and stop there.

Otherwise pick the one cleanup that addresses a proven recurring cost. Start with the affected paths. Inspect the original before acting on a summary. If nothing warrants a change, say so and stop.

Prefer removing unnecessary work, then reusing an existing path, then a built-in. Before removing a wrapper, check callers, public contracts, error handling and side effects. Keep the diff reviewable in five minutes. Preserve test coverage. Fix flaky tests at the cause without sleeps or retries.

Report the observed improvement, how you verified it and any remaining risk. Label estimates.
