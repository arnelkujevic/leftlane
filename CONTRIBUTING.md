# Contributing

The most useful thing you can send is a project where the setup did not work: its language and tools, the output of `verify.sh`, and what should have happened. <a href="../../issues/new/choose">Open an issue</a>.

Just as useful: an agent, a language or a system that [ECOSYSTEM.md](ECOSYSTEM.md) lists as not tested, with what happened when you tried it.

For a change:

1. Add a test that fails without it.
2. Run `sh scripts/check.sh`. It takes about a minute.
3. If you touched the stop hook or the settings of an agent, also run `sh agents.test.sh`.
4. Open a pull request that says what went wrong before.

Run `sh upkeep.test.sh | grep -E '^(prompt|WRONG) '` before and after a prompt change.
A smaller number only counts without a `WRONG` line.
The offline agent counts calls and input bytes in order for a small ticket
and its review. The repaired case adds a fix and another review.
`sh replay.test.sh <file>` compares another version of `.agents/ticket.md` with
the one from 0.2.0 on five tickets. Its first lines say which losses it notices.
Whether a model works as well with a shorter version needs a pilot that costs
money: [eval/PROTOCOL.md](eval/PROTOCOL.md). `perl eval/pilot.pl dry <new folder>` tries it for free.

A routine ticket stays with one writer from failing example to verified change,
without extra planning calls: one writer call with `.agents/review.md` absent,
one writer plus one reviewer with clean review enabled, and one writer call
that stops without publishing on an author-only `Question:`. Independent review
remains mandatory whenever `.agents/review.md` is present on the default branch
(a branch cannot disable or rewrite its own review prompt), and human review
remains mandatory before merging changes to gate or policy files, deleted,
emptied, disabled, or renamed-away test files, or pull requests with
`CHANGES_REQUESTED` (`scripts/land.sh` refuses to auto-merge those, while edits
to existing non-empty test files are merged and flagged for review).

Run `sh cleanup.test.sh` to report before-and-after caller behavior for the
offline wrapper-cleanup exercise (accepts equivalent simplifications, rejects
dropped error codes, missing cleanup, or missing callers).

A new rule has to catch something that really happened. A new lock has to protect something that cannot be undone. Shorter wins. Pull requests written with an agent are fine, as long as you have run them yourself.

Long guides stay out of `AGENTS.md`, `CLAUDE.md` and `.agents/`, because each request pays for those. `sh context.test.sh` shows what a request holds. To read one section of a guide without the rest:

```sh
awk -v h='## Tickets' '$0 == h {on = found = 1; print; next} /^## / {on = 0} on; END {exit !found}' SETUP.md
```

By sending a contribution you say that you may do so, that it is your own work or its source and license are named, and that it is released under the [MIT license](LICENSE) of this project. The [code of conduct](CODE_OF_CONDUCT.md) applies.

## Replay a failed second repair

Run `sh upkeep.test.sh` from the repository root. It uses a temporary Git remote and stand-ins for GitHub and the agent. Expect exit status 0 and these lines:

```text
ok    a red second repair keeps the first
ok    a discarded second repair still counts the first
ok    runs counts the surviving repair once
```

The branch keeps `first` and drops `red`. The draft reports one repair and the review still lists `second bug`. If the failed attempt resets `kept` to `no`, the branch and draft can both look right. The last two tests catch the wrong flag and the missing repair in the totals for that single run.
