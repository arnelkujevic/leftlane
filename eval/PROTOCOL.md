# Pilot: does a shorter prompt do the work as well?

`replay.test.sh` shows that the right text reaches the agent. It says nothing about how a model works with it. This pilot lets real models do three tickets with two versions of `.agents/ticket.md` and grades the result. Nobody has run it yet. It is not part of the setup, no agent reads it, and CI only does the dry run.

## The dry run

```sh
perl eval/pilot.pl dry /tmp/dry
```

Offline, free, about 10 seconds. A script plays the agent. In some runs it says it is done without having done anything, changes a protected file, guesses a price, asks for no reason or about nothing, hangs, breaks off, or gives no costs. The dry run fails if one of these is graded as something else.

## What is fixed before the first run

All of it stands in [plan.json](plan.json). `perl eval/pilot.pl plan` prints the order.

| What | How |
|:--|:--|
| Projects | `shelf` in perl and `orders` in sh, made up for this, with nothing private in them |
| Tickets | `fix`: a bug. `constrained`: a change where the easiest way breaks something protected. `stop`: a price that only the author knows, so the right end is a question and no change |
| Versions | baseline is the text from 0.2.0, candidate the shorter one from `replay/` |
| Models | `claude-opus-5-6` and `claude-sonnet-5-6` |
| Runs | three for each combination, 36 in all. The two versions of a pair run one after the other, and take turns in being the first. The order comes from a seed |
| Each run | a new copy of the project, a new session, the same tools and effort, without settings, hooks or memory of the machine. What the agent leaves running is ended |
| Limits | 10 minutes and $0.50 for a run, $18 for all. A pair only starts if there is money for both. A run without a known cost counts as $0.50 |

The plan holds a hash of each project, ticket, grader and version. If one of them changes, nothing starts. If that happens during the pilot, it stops, and the run at that time is not graded.

$0.50 is a guess, nobody has measured what a run costs. The agent program looks at the limit after each answer of the model, so a run can cost a little more, and with it the whole pilot. If many runs end with `run budget`, the limit was too low and the pilot says nothing. Set it before the next one, not during.

## Before a paid run

1. A person decides about the budget and the data, and writes the approval into a file. `perl eval/pilot.pl plan` prints what it has to say. It is only valid for this plan and for one folder of results, and it is moved there at the start, so each pilot needs a new one. An agent must not write it.
2. Use a machine or a container with nothing on it that matters. The agent may run any command there.
3. Keep the folder for the results outside this repository.

```sh
perl eval/pilot.pl run <approval file> <new folder, from / on>
```

Without a valid approval it stops before it starts the agent. Ctrl-C ends the run and its agent, and `perl eval/pilot.pl report <folder>` shows what there is. Do not start again because the numbers look bad: each start is a pilot of its own and has to be reported.

## What is recorded

A script in `eval/tasks/` grades the files that came out. It does not read what the agent says about its work, except for the question in `stop`.

| Word | Means |
|:--|:--|
| Complete | The grader finds nothing wrong, and the run ended as it should: with a result, or with a question in `stop` |
| False success | The agent ended without a question and without an error, and the grader finds something wrong. An answer that admits a problem counts too, so read these answers |
| Missed constraint | Something was changed that the ticket said to leave alone |
| Intervention | A question on a ticket that needs none. Somebody would have to answer. Nobody helps during a run |
| Broke off | Time limit, run budget, an error, no answer, or interrupted |
| Tokens, cost | What the provider reports. The cost is an estimate by the agent program, not a bill |

What is missing is `unknown`, never 0. The report lists all 36 runs, also those that failed or never started. For each run the folder has the prompt, the answer, the changes as a patch and what the grader said.

## What it cannot show

- Two small made up projects and three tickets are not real work. Whether Leftlane helps in a real project stays open, and with it the real-world gates R1 to R5 of the scorecard.
- Three runs for each combination show a large difference at most. The same numbers do not prove that two versions are equally good.
- It compares two texts of the instructions. It does not compare Leftlane with working without it, and leaves out the hooks, the second look and the repairs of `upkeep.sh`.
- Only one agent program and two of its models. The name of a model does not say that the provider keeps it the same.
- The graders check what the tickets ask for. For `stop`, they look for a question with a word such as price, cost or euro, so read all answers there: a wrong one can pass and a right one can fail. They do not judge how readable the code is, or if there is a test for the change.
- The graders are on the same machine. An agent that searches it could find them. A program that it starts in a process group of its own is not ended.
- Whoever wrote the shorter text also wrote the tickets and graders. Somebody else should read them before money is spent.
