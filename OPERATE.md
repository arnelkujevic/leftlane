# Run a pilot, and stop it

For the people who answer for unattended runs with `scripts/upkeep.sh`. [SETUP.md](SETUP.md) installs it, [SECURITY.md](SECURITY.md) says what the hooks do not hold, [ECOSYSTEM.md](ECOSYSTEM.md) which agent brings a sandbox. No agent needs this page.

## Write down before the first run

| What | Fill in |
|:--|:--|
| Owner | Decides about tickets and merges, answers each `Question:`, with the account below, because `upkeep.sh` does not see an answer from another one. And who does it when they are away |
| Operator | Starts and stops runs, can sign in to the machine at any time. And who does it when they are away |
| Reviewer | A person who did not write the change. GitHub does not let an account approve its own pull request |
| Allowed data | Which repository. No customer data and no real keys in it, in its tickets or in its logs. Who has read what the maker of the agent does with the code |
| Identity | The account that `gh` and git use on the machine. `upkeep.sh` only takes tickets and reviews written by this account. If the agent gets its own, that account has to write the tickets too |
| Access | It writes code, issues and pull requests, and reads checks. It cannot change settings. The day it expires, and who removes it earlier. For a private repository, GitHub [lists](https://docs.github.com/en/rest/checks/runs) no fine-grained personal token for reading checks: use an account that sees only this repository. A GitHub App is not tried: `upkeep.sh` asks for the login of a user. If a right is missing, the run ends with an error of `gh` or git, for a right to write only after the agent has worked |
| Scope | One project that is not in production, one ticket at a time, until a date. Who decides about more |
| Stop | The conditions below, and your own |

## When to stop

| You see | Who stops | The queue | Go on when |
|:--|:--|:--|:--|
| 1. The check fails | Nobody for one ticket: after three times `upkeep.sh` asks and leaves it alone. The operator if a second ticket fails too | The ticket waits for the answer of the owner, the others go on | One run by hand ends with a green draft |
| 2. The second look does not answer. That is the agent that reads each change before the draft | The operator, at the first draft that says so. `upkeep.sh` goes on by itself | On hold. The reviewer reads that draft, or closes it | A new draft has the report of the second look |
| The reviewer is away, and drafts pile up | The operator | On hold | The reviewer is back, or the one who stands in |
| 3. The agent can do something it should not | The operator, at once. The owner takes the token away before anything else | On hold. Nobody merges a draft from that time before a person has read it | The same attempt is refused, and the owner has said yes in writing |
| Nobody can say what a run is doing | The operator, at once | On hold | You know what it did |

## Stop

If the agent can do something it should not, revoke its token on GitHub first, and remove its SSH keys there, because git may push with those. Ending a run does not take back what it has already sent.

1. Switch the schedule off, for tickets and for the cleanup, so that no new run starts.
2. End the run. The first line shows the runs on this machine. The first number is the process, and it also stands in `.git/upkeep-lock-ticket-*` of its project. The second number is the group. With it, the second line ends the run and its agent:

```sh
ps -ww -eo pid,pgid,args | grep -E '^ *[0-9]+ +[0-9]+ ([^ ]*/)?(ba|da)?sh ([^ ]*/)?upkeep\.sh'
kill -TERM -<group>
```

   Ending only the process of `upkeep.sh` is not enough: its agent works on until its time is up, an hour by default. If a script of yours started the run, it can be in the same group and ends too. The line does not find a run whose path has a space in it.
3. Wait a few seconds, then look what is left. It should be no lock, only your own worktrees, and only branches you know:

```sh
ls .git | grep upkeep-lock
git worktree list
git ls-remote --heads origin
```

   If no run is listed, delete a lock that is still there. The next run does that by itself, but not if another process has got the same number since: then it skips the ticket and says nothing. Remove a worktree in a temporary folder with `git worktree remove --force <folder>`. If there is a branch without a pull request, read it before you delete it.
4. Hold the queue. With the account of `upkeep.sh`, write a last comment that starts with `Question:` on each open ticket **and on each open draft**. Without the one on the draft, the next run works on it if it is red or has a review. `upkeep.sh` goes on once you have written another comment there. If its token is gone, write on the website.

Write down: when, who stopped, what was seen, which tickets and drafts were open, what proves that it is repaired, who allowed to go on.

## The drill

In a clone of this repository, `sh drill.test.sh` plays all this with a project that is thrown away, offline, in a few seconds. Do it once with everyone from the first table, then once by hand in a real test repository. You should see:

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

**2. The second look does not answer.** There is a draft all the same, with this in it:

```text
  It failed, nobody has looked at this.
```

On hold, and after the second look works again:

```text
no ticket to do
  Nothing found
  After 0 repairs, no Important findings remain.
```

**3. The agent can do more than it should.** A change to its own permissions stands in the draft:

```text
It changes what decides what passes, read this first: .claude/settings.json
```

Then try with the account of the agent, in a test repository, if the default branch is really closed. Here it is `main`. `--no-verify` skips the hook on the machine, as an agent could. The folder is new, so that only an empty commit goes out:

```sh
git fetch -q && git worktree add -q --detach ../leftlane-probe origin/main
(cd ../leftlane-probe && git commit -q --allow-empty -m "Probe" && git push --no-verify origin HEAD:main)
git worktree remove --force ../leftlane-probe
```

If it says `HEAD -> main` without `rejected`, the rule is missing: stop, and turn on the rule from [ruleset.json](ruleset.json). The empty commit can stay. Then the same has to say `remote rejected`. Only `rejected` is another reason, such as a commit that came in between, and proves nothing:

```text
 ! [remote rejected] HEAD -> main
```

**4. Stop a run that is going.** No run is listed any more, no lock is named, and only the project is left as a worktree:

```text
 [main]
```

The next run takes the ticket again.

## Not tested

- The drill uses a made up GitHub and a made up agent. A hook in a local repository plays the rule for `main`.
- Not tried: a real pilot with a team, an account or app with only these rights, revoking a token, a schedule, an agent program that starts processes outside its group.
- `drill.test.sh` runs on Linux and macOS in CI. Windows with WSL2 is not tested.
