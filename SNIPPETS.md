# Prompts for one decision

Copy one quote and replace the bracketed input. These prompts are optional. Setup leaves this file in the kit. Use approved inputs only. A request to investigate grants no permission to edit, upload data or publish results.

## Define the outcome

> For [task], the user must be able to [outcome]. Preserve [constraint]. Choose the approach. Demonstrate success and one refusal or recovery through the real entry point. If that path is unavailable, state exactly what remains unverified.

## Check a trust boundary

> Trace [action] from input to side effect. Name the identity, the resource at risk and the control that can deny the action. Use a harmless fixture to verify denial. Report any authority the test cannot establish. Do not grant new access.

## Choose the right test

> For [failure], find the smallest public boundary that reproduces it. Show the failing case and a valid control. If several components interact, exercise the user journey too. Preserve existing coverage.

## Find the relevant code

> Start at [entry point]. Follow one input to the output and find its nearest test. Return paths and symbols. Stop once you can name the change site and a case that would disprove your diagnosis.

## Read less without losing the failure

> For [command], retain the exit status and first failing assertion. Give the relevant lines and their source location. If the summary hides a cause, inspect the original locally before concluding. Report any truncation. Keep raw logs private.

## Simplify a design

> For [proposed abstraction], try omitting it, reusing a caller's existing path, then using a built-in. Give the smallest option that preserves the public contract and one case that would require more.

## Audit a diff

> Inspect only [diff] and its direct callers. Find one redundant wrapper, duplicated rule or test that cannot fail. Name the behavior that must survive and how to prove it. If there is no evidence, stop.

## Challenge a premise

> What assumption makes [proposal] necessary? Find the cheapest observation that would overturn it. Report the observation before recommending a change.

## Catch a mistake earlier

> Reproduce [correction]. Identify the earliest reliable place to catch it. Propose one check and one valid input that must still pass.

## Turn a failure into an evaluation

> From [sanitized example], derive one replayable task. Specify the starting revision, allowed inputs, user-visible result and a plausible wrong answer that the evaluator must reject. Keep the solution out of the task.

## Cut tool latency

> Time [slow operation] and one alternative on the same input. Separate waiting from execution. Compare results and exit status. Report the timings and any difference in behavior.

## Shorten CI

> For [workflow run], identify the longest chain of dependent jobs. Name one independent step that can overlap safely. Estimate the time saved and the change in total runner minutes. Preserve required checks and artifact dependencies.

## Review comments

> Read comments touched by [diff]. Flag stale claims or repetition. Preserve the reason for a surprising decision. Show one example and its supporting line.

## Hand off a decision

> For [question], give the chosen option, the alternative ruled out, a commit and test that support the choice, and what would reopen it. Leave out conversation history. If the revision changed, recheck the evidence.

## Give a decision-ready update

> Start with what the user can now do. Give the strongest observed result and its command. Label inference separately. End with the unresolved risk or decision, if any.

Example from the review setup change

> Projects can decline automated review while keeping their own policy file. A disposable installation preserved the existing file and left review absent on a fresh opt-out. An already enabled default branch still needs an approved policy change.

[Source notes](SOURCES.md#dated-source-notes) · [Team workflow](TEAM.md)
