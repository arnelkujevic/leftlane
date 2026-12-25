Look at the change below with fresh eyes. You did not write it. Change nothing, only report.

Read the code around it. Look for what is wrong: a case that breaks, a cause that is still there, a test that would pass without the change or was weakened, something the task did not ask for, a new package without a reason. Leave out taste and what `scripts/check.sh` finds.

At most five findings, the worst first. Each names file and line, what goes wrong with which input, and the command that shows it with its output. Try it in a copy outside the project. Could you not try it, write "not tried" and why. If the mistake is in other places too, name them. Say which ones were there before the change. If you find nothing, say "Nothing found" and what you looked at.
