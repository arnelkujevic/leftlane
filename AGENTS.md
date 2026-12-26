# Leftlane

Sets up any project for coding agents, and tries every part to see if it works.

Docs: [VISION.md](VISION.md), [SETUP.md](SETUP.md), [ECOSYSTEM.md](ECOSYSTEM.md).

```sh
# everything, about a minute
sh scripts/check.sh
# one part, here the stop hook. ls *.test.sh names the others
sh stop.test.sh
```

- After a change to the stop hook or an agent's config: `sh agents.test.sh`, with the five programs installed, because each reads its settings in its own way.
- POSIX sh and perl, no dependencies. It has to run on Linux and macOS, so no GNU-only flags.
- What SETUP.md copies into other projects stays free of anything about this repository, and of any language, because it has to fit every project.
- A new line in `verify.sh` needs a planted mistake in `verify.test.sh` that it finds, so every check is proved to catch something.
- What the setup promises has to be tried by `verify.sh` or a test. If it cannot be, the text says so, so that nobody trusts it blindly.
- Text: short, plain, no slogans, no comparisons with others, so readers get the facts fast.

## How to work

- A new test counts once you have seen it fail without the change, so you know it catches the bug.
- Do only what was asked; list other worthwhile work at the end and leave it alone, because each extra has to be read too.
- Give a command that could hang a time limit: `scripts/limit 120 <command>`. If it runs out, find out why before you raise it, because a hang hides a fault.
- Still red after three different fixes, or blocked on purpose: stop and say what you tried, because a person may know the reason. Do not skip a test, weaken the check or work around a block. If the check itself is wrong, change it in a commit of its own and say why.
- Done means `scripts/check.sh` is green and you have used the change like a user would, `scripts/try.sh` is the start. Show the output, and say what you did not check, so that a person knows where to look.
- Before a pull request, let a fresh agent look at the change with `.agents/review.md`, if that file exists, because you overlook your own mistakes. Fix what is right, and put the rest into the pull request.
- A mistake that came up twice becomes a type, a lint rule or a test, because text gets forgotten.
