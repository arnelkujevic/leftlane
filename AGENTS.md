# Leftlane

Sets up any project for coding agents, and tries every part to see if it works.

Docs: [VISION.md](VISION.md), [SETUP.md](SETUP.md), [ECOSYSTEM.md](ECOSYSTEM.md).

```sh
# everything, about a minute
sh scripts/check.sh
# one part: verify, land, stop or upkeep
sh stop.test.sh
```

- After a change to the stop hook or an agent's config: `sh agents.test.sh`, with the five programs installed.
- POSIX sh and perl, no dependencies. It has to run on Linux and macOS, so no GNU-only flags.
- What SETUP.md copies into other projects stays free of anything about this repository, and of any language.
- A new line in `verify.sh` needs a planted mistake in `verify.test.sh` that it finds, so every check is proved to catch something.
- What the setup promises has to be tried by `verify.sh` or a test. If it cannot be, the text says so.
- Text: short, plain, no slogans, no comparisons with others, so readers get the facts fast.

## How to work

- A new test counts once you have seen it fail without the change, so you know it catches the bug.
- Do only what was asked; list other worthwhile work at the end and leave it alone.
- Give a command that could hang a time limit: `scripts/limit 120 <command>`. If it runs out, find out why before you raise it.
- Still red after three different fixes, or blocked on purpose: stop and say what you tried. Do not skip a test, weaken the check or work around a block. If the check itself is wrong, change it in a commit of its own and say why.
- Done means `scripts/check.sh` is green and you have used the change like a user would, `scripts/try.sh` is the start. Show the output, and say what you did not check.
- Before a pull request, let a fresh agent look at the change with `.agents/review.md`, if that file exists. Fix what is right, and put the rest into the pull request.
- A mistake that came up twice becomes a type, a lint rule or a test.
