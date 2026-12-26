# Update, and take an update back

`<kit>` is a fresh clone of this repository. Run this in the folder of your project, on a branch.

## Update

```sh
sh <kit>/update.sh .
```

It replaces the files your project has not changed since the setup. It keeps the ones you changed, leaves deleted ones deleted and adds no new ones: compare with section 2 of [SETUP.md](SETUP.md) for those. Read `git diff`, run `sh scripts/check.sh`, then commit. A second run changes nothing.

## Take it back

```sh
sh <kit>/update.sh --undo .
git config core.hooksPath || cp -p .githooks/* "$(git rev-parse --git-path hooks)/"
```

The first line puts back every file that the update replaced, with its executable bit, and `.agents/installed`. It does the same if the update broke off halfway or is committed already. Nothing is committed and no other file is touched. If one of these files changed after the update, it names it and changes nothing.

The second line turns the old push hook on again, because git does not run `.githooks` itself. If it prints a path, your hooks are there and you have to look at them yourself.

Then `sh scripts/check.sh`, and commit. `git diff --stat <commit before the update> -- <file>` prints nothing for a file that is as it was.

It works in the clone where you ran the update, and only for the last one, because the old files are in its `.git` folder. Anywhere else, look at the commit with `git show --stat <commit>` first. If it holds only the update, `git revert <commit>` takes it back. If it holds other work too, that would go as well.

## What you restore yourself

`update.sh` changes none of these. Write down the old value before you change one for a new version.

| Where | What |
|:--|:--|
| Each clone | the active hook in `.git/hooks`, or the path in `core.hooksPath` |
| Each machine | the version of each agent, its trust in this folder, your own settings such as `~/.claude/settings.json`, `bubblewrap` and `socat`, a schedule for `upkeep.sh` |
| GitHub | the rules for the default branch, required checks and approvals, secrets and environments, Dependabot, auto-merge |

`upgrade.test.sh` tries this page, from 0.1.0 to the version here. Not tested: `git revert`, and in this table everything but the hook in `.git/hooks`.
