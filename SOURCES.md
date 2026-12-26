# Sources

The ideas behind this, and where to read more. No code was copied.

| Idea | What it became here | Read more |
|---|---|---|
| "Done" is a claim until a check has run | `scripts/check.sh`, the stop hook, the same check on GitHub | [Claude Code: give it a check to run](https://code.claude.com/docs/en/best-practices#give-claude-a-check-to-run) |
| A check is only worth something if it notices a mistake | `verify.sh` | [Mutation testing for the agentic era](https://blog.trailofbits.com/2026/04/01/mutation-testing-for-the-agentic-era/), Trail of Bits |
| Rules belong in code. A sentence is the last resort | "A mistake that came up twice becomes a type, a lint rule or a test" | [Harness engineering](https://openai.com/index/harness-engineering/), OpenAI |
| Agents copy what they find, so clean up regularly | `scripts/upkeep.sh cleanup` | the same article |
| Leave decisions to the model, and give what it runs an end | `scripts/limit`, and only a few rules | [FreeHand](https://github.com/microsoft/FreeHand) and [its paper](https://arxiv.org/abs/2612.02442), Microsoft |
| Instructions help with what an agent cannot know, not with how to work | a short `AGENTS.md`, no skills | [Evaluating AGENTS.md](https://arxiv.org/abs/2602.11988), and a [test of popular skills](https://relai.ai/blog/1-2m-github-stars-6-skills-most-made-claude-code-codex-and-antigravity-worse) by RELAI, which sells such tests |
| One file for every agent | `AGENTS.md` | [agents.md](https://agents.md/) |
| One stop hook for every agent | `scripts/stop.sh` | hooks in [Claude Code](https://code.claude.com/docs/en/hooks), [Codex](https://learn.chatgpt.com/docs/hooks.md) and [Gemini CLI](https://geminicli.com/docs/hooks/reference/) |
| Whoever passes on what an agent wrote is responsible for it | a second look before the pull request, and a person who merges | [The No AI Slop Manifesto](https://www.slopmanifesto.com/), and [its text](https://gist.github.com/dexhorthy/4cc96f01be5b1208519e75dad250a948) |

## How we choose a workflow

These are design references. The choices in the last column are Leftlane's own. Results reported by other projects do not measure Leftlane.

| Source | Idea examined | Decision |
| --- | --- | --- |
| Anthropic, [Building effective agents](https://www.anthropic.com/research/building-effective-agents) and [multi-agent research](https://www.anthropic.com/research/multi-agent-research-system) | Simple loops and independent parallel searches | One writer per behavior. Split independent investigations when there is a clear question for each reader. |
| Anthropic, [sandboxing](https://www.anthropic.com/research/claude-code-sandboxing) and [containment](https://www.anthropic.com/research/how-we-contain-claude) | Filesystem, credentials and network access | Require explicit isolation evidence for sensitive work. [Manual review procedure](TEAM.md#separate-trust-boundaries). |
| Anthropic, [context engineering](https://www.anthropic.com/research/effective-context-engineering-for-ai-agents) and [agent memory](https://www.anthropic.com/research/components-of-agent-memory) | Retrieve relevant information as work proceeds | Start from the ticket and tests. Retain decisions with an owner and an executable example. |
| [NVlabs Nanolize](https://github.com/NVlabs/nanolize/blob/main/nano-skill/SKILL.md) and [Ponytail](https://github.com/DietrichGebert/ponytail) | Trace callers and reuse existing behavior | Ask for the smallest complete change. Keep the project's regression and integration checks. |
| Lauren Tan, [verification example](https://github.com/poteto/verification-skill-example), [Brainmaxxing](https://github.com/poteto/brainmaxxing) and [Noodle](https://github.com/poteto/noodle) | Feature maps, persistent notes and orchestration | Use a reviewed [behavior map](TEAM.md#shared-context). Avoid automatic transcript ingestion and a permanent agent queue. |
| [Matt Pocock's TDD skill](https://github.com/mattpocock/skills/blob/main/skills/engineering/tdd/SKILL.md) | Exercise one slice through its public interface | Show one observable failure before fixing it. Check the user path after the suite. |
| [Theo's tstack](https://github.com/t3dotgg/tstack) | Follow a PR through CI and handle review feedback | Have an owner follow the result. Keep the repair limit and a human merge decision. |
| [LeanCTX](https://github.com/yvgude/lean-ctx) and [Microsoft FreeHand](https://github.com/microsoft/FreeHand) | Select context for a task and keep the runtime small | Hand off paths, commands and evidence. No proxy or additional runtime is required. |
| [Google Cloud Knowledge Compiler](https://github.com/GoogleCloudPlatform/knowledge-compiler) | Linked Markdown notes, provenance and a graph across sessions | Share reviewed decisions. Keep scratch notes private. The project states that it has no official Google support. |
| [Matt Pocock on handoffs](https://www.aihero.dev/skills-handoff) and [Theo on agent tools](https://t3.gg/blog/post/what-is-a-harness) | Transfer a small record between sessions and distinguish the model from the tools it can use | Preserve the decision and verification commands. Check access again on the receiving runner. |
| [Google knowledge-graph](https://github.com/google/knowledge-graph) | Structural queries and node-level diffs | A candidate for finding relevant symbols. Its README describes a staging skeleton. Shared memory and access control remain separate concerns. |

The earlier [14-article review](https://github.com/arnelkujevic/leftlane/pull/5) and [55-requirement follow-up](https://github.com/arnelkujevic/leftlane/pull/8) summarize prior work. They do not provide a complete scoring rubric. For a reproducible assessment, record the source revision, criterion, test, platform, result and weight for each item. Mark missing evidence as unknown.

## Prompt choices

| Reference | What to keep |
| --- | --- |
| [Claude Code best practices](https://code.claude.com/docs/en/best-practices) and [Anthropic on agent evaluations](https://www.anthropic.com/research/demystifying-evals-for-ai-agents) | Give the agent a way to verify the result. Evaluate the resulting state and leave room for different valid approaches. |
| [OpenAI's Astra guide](https://developers.openai.com/api/docs/guides/latest-model) and [prompting guide](https://learn.chatgpt.com/docs/prompting) | Remove broad defaults one at a time. Preserve the output formats consumed by upkeep. Compare the same tasks at the same reasoning effort. |
| [Lauren Tan's pstack principles](https://github.com/cursor/plugins/blob/main/pstack/docs/guide/08-principles.md) | Check for reuse before adding code. Demonstrate the actual result. Keep [occasional corrections](TEAM.md#when-an-agent-does-too-much) outside the default prompt. |
| [Matt Pocock on writing for agents](https://www.aihero.dev/skills-writing-for-agents) and [Simon Willison on red/green TDD](https://simonwillison.net/guides/agentic-engineering-patterns/red-green-tdd/) | Keep the ticket short. Show that the regression test detects the original failure. |
| [Theo's catch-up workflow](https://github.com/t3dotgg/tstack/blob/main/skills/catch-up/SKILL.md) and [Mario Zechner on Pi](https://mariozechner.at/posts/2025-11-30-pi-coding-agent/) | Restore only the context needed to continue. Keep permissions explicit. A recap request alone grants no permission to publish or close work. |

The [short troubleshooting prompts](TEAM.md#when-an-agent-does-too-much) adapt [Lauren Tan on earlier checks](https://x.com/poteto/status/2134680206749352047), [Theo on recurring failures](https://x.com/theo/status/2136193760891724100), [tool latency](https://x.com/theo/status/2136193757372686745) and [cleanup](https://x.com/theo/status/2136193762397438207), and [Matt Pocock on comments](https://x.com/mattpocockuk/status/2123798388227403983). Limit the input to an approved example or the current diff. Keep private histories out of the prompt.
