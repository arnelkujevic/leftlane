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
