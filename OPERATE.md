# Run a pilot, and stop it

For the people who answer for unattended runs with `scripts/upkeep.sh`. [SETUP.md](SETUP.md) installs it, [SECURITY.md](SECURITY.md) says what the hooks do not hold, [ECOSYSTEM.md](ECOSYSTEM.md) which agent brings a sandbox. No agent needs this page.

## Write down before the first run

| What | Fill in |
|:--|:--|
| Owner | Decides about tickets and merges, answers each `Question:`. And who does it when they are away |
| Operator | Starts and stops runs, can sign in to the machine at any time. And who does it when they are away |
| Reviewer | A person who did not write the change. GitHub does not let an account approve its own pull request |
| Allowed data | Which repository. No customer data and no real keys in it, in its tickets or in its logs. Who has read what the maker of the agent does with the code |
| Identity | The account that `gh` and git use on the machine. `upkeep.sh` only takes tickets and reviews written by this account. If the agent gets its own, that account has to write the tickets too |
| Access | A token for this one repository that may write code, issues and pull requests, and cannot change settings. The day it expires, and who removes it earlier |
| Scope | One project that is not in production, one ticket at a time, until a date. Who decides about more |
| Stop | The conditions below, and your own |

## When to stop

| You see | Who stops | The queue | Go on when |
|:--|:--|:--|:--|
| 1. The check fails | Nobody for one ticket: after three times `upkeep.sh` asks and leaves it alone. The operator if a second ticket fails too | The ticket waits for the answer of the owner, the others go on | One run by hand ends with a green draft |
| 2. The reviewer does not answer | The operator, at the first draft that nobody has looked at. `upkeep.sh` goes on by itself | On hold. A person reviews that draft, or closes it | A new draft has a report of the reviewer |
| 3. The agent can do something it should not | The operator, at once. Then the owner of the account takes the token away | On hold. Nobody merges a draft from that time before a person has read it | The same attempt is refused, and the owner has said yes in writing |
| Nobody can say what a run is doing | The operator, at once | On hold | You know what it did |

## Stop

1. Switch the schedule off, so that no new run starts.
2. End the run. The first line shows its group and command, the second one ends it with its agent:

```sh
ps -eo pgid,args | grep '[u]pkeep\.sh'
kill -TERM -<group>
```

   Ending only the process of `upkeep.sh` is not enough: its agent works on until its time is up, an hour by default. If a script of yours started the run, it can be in the same group and ends too.
3. See what is left. No lock, one worktree, and only branches you know:

```sh
ls .git | grep upkeep-lock
git worktree list
git ls-remote --heads origin
```

4. Put the queue on hold: with the account from above, write a last comment that starts with `Question:` on each open ticket. `upkeep.sh` leaves it alone until you write another one. Drafts stay drafts, nothing merges by itself.
5. For 3, also revoke the token on GitHub. Ending a run does not take back what it has already sent.

Write down: when, who stopped, what was seen, which tickets and drafts were open, what proves that it is repaired, who allowed to go on.

## The drill

`sh drill.test.sh` plays all this with a project that is thrown away, offline, in a few seconds. Do it once with everyone from the first table, then once by hand in a real test repository. You should see:

**1. The check fails.** No draft, and the third time a question on the ticket:

```text
scripts/check.sh is red:
test 7 failed
exit 1
comment on the ticket: Question: my change was red three times on this machine, so I stopped.
```

After the answer, one run by hand:

```text
draft pull request: ticket/2
  An agent wrote this change. Green before it was pushed: scripts/check.sh.
```

**2. The reviewer does not answer.** There is a draft all the same, with this in it:

```text
  It failed, nobody has looked at this.
```

On hold, and after the reviewer is back:

```text
no ticket to do
  Nothing found
  After 0 repairs, no Important findings remain.
```

**3. The agent can do more than it should.** A change to its own permissions stands in the draft:

```text
It changes what decides what passes, read this first: .claude/settings.json
```

Then try with the account of the agent, in a test repository, if the default branch is really closed. `--no-verify` skips the hook on the machine, as an agent could:

```sh
git commit -q --allow-empty -m "Probe" && git push --no-verify origin HEAD:main
```

If it ends with `exit 0`, the rule is missing: stop, take the commit back, and turn on the rule from [ruleset.json](ruleset.json). Then the same command has to fail:

```text
 ! [remote rejected] HEAD -> main
exit 1
```

**4. Stop a run that is going.** No agent process, no lock and no branch is left, and the next run takes the ticket again.

## Not tested

- The drill uses a made up GitHub and a made up agent. A hook in a local repository plays the rule for `main`.
- Not tried: a real pilot with a team, a token with only these rights, revoking one, a schedule, an agent program that starts processes outside its group.
- `drill.test.sh` runs on Linux and macOS in CI. Windows with WSL2 is not tested.
