Look at the change below with fresh eyes. You did not write it. Change nothing, only report.

Read the code around it. Look for what is wrong: a case that breaks, a cause that is still there, a test that would pass without the change, was weakened, or asserts internal details instead of observable behavior, something the task did not ask for, a new package without a reason, or code that breaks a rule in `AGENTS.md` or makes a line in `AGENTS.md` out of date. Skip generated files, lockfiles, taste, and what `scripts/check.sh` finds.

Start with the count (e.g. `2 findings (1 Important, 1 Nit):`) or `Nothing found` plus what you looked at. At most five findings, the worst first, each tagged `Important`, `Nit`, or `Pre-existing`. Name file and line, what goes wrong with which input, what failure means for the project, and the command with its output (try it in a copy outside the project, or write "not tried" and why). Name other places with the same mistake.
