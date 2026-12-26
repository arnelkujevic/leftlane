# Design decisions

[Run a ticket](README.md#one-ticket-one-loop) · [Team guide](TEAM.md) · [Sources](SOURCES.md)

## One owner follows the evidence

A single agent can reproduce a failure, change the code, check it and try the result. Splitting those steps across permanent planner, implementer and tester roles forces each role to reconstruct the same context. Keep that loop together. When an independent reader can challenge an assumption, give them a fixed diff and the original intent.

The unit of work is an observable behavior. Before introducing a new abstraction, check whether an existing command or a smaller change covers every affected caller. A shorter diff that drops error handling or weakens a test fails this standard.

## Put durable knowledge where it can be checked

A repeated mistake should lead to a failing example. A project-specific command belongs in the short project guide. A policy that matters at merge time belongs in the repository rules. Open the relevant files on demand. A shared memory service would need evidence that it improves retrieval enough to justify its retention, access and maintenance costs.

## Measure the trade

The question for a second review is how often it catches a defect that a person would otherwise have to repair. Track time and kept repairs, then inspect the findings and sample merged changes for missed bugs. Leftlane has not established that agents write better code with this setup.

Tests use simulated GitHub and agent responses for upkeep and landing. The separate agent suite runs real clients with a simulated model. [Compatibility](ECOSYSTEM.md) records the gaps. A team should repeat the [pilot](TEAM.md#pilot-and-rollback) on its own infrastructure.

## Quality control

A mistake that came up twice becomes a check, a second agent looks at a change before `scripts/upkeep.sh` opens a pull request, and a person decides what gets merged.

AI agents wrote most of Leftlane. Arnel Kujevic decides what gets merged and is responsible for it.
