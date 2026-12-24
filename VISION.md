# Vision

A coding agent stops to ask about small things, or it says "done" and nobody notices that the tests fail. More rules in a prompt do not fix that, because the agent can ignore them. We put the rules into the repository, where a script can check them.

## Principles

1. An agent may do anything that can be undone. We need a reason for each question it has to ask you.
2. We lock only what cannot be undone. That is deleting work that was never committed, publishing a key and writing outside the project.
3. We test every part of the setup in your project. If we could not test a part, the report says so.
4. Only `scripts/check.sh` knows your language. The other scripts call it.
5. The rules are in `AGENTS.md`, git hooks and shell scripts. If you change the agent, you keep them.
6. After the setup, no service or account of ours is involved. You have a few files that you can read, change and delete.

## AI slop

The [No AI Slop Manifesto](https://www.slopmanifesto.com/) calls it slop when reading something takes more effort than its author put into it. Leftlane does three things against that. A mistake that came up twice becomes a check, a second agent looks at a change before `scripts/upkeep.sh` opens a pull request, and a person decides what gets merged.

AI agents wrote most of Leftlane. Arnel Kujevic decides what gets merged and is responsible for it.

## Goals

We have not reached any of these yet.

- An agent takes a ticket and delivers a finished pull request without a person in between. A person still decides what gets merged.
- Every agent in [ECOSYSTEM.md](ECOSYSTEM.md) can do everything in the table, tested with the real program.
- An agent that did not write Leftlane sets it up in a project we have never seen, and nobody has to correct anything.
