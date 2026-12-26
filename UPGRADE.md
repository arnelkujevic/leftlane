# Update, and take an update back

`update.sh` replaces the files your project has not changed since the setup. It keeps the ones you changed, leaves deleted ones deleted, and adds no new ones. Do this in the root of your project, on a branch. `<kit>` is a fresh clone of this repository.

## 1. Before

```sh
files() { sed 1d .agents/installed | cut -d' ' -f2-; echo .agents/installed; }
git status --short -- $(files)
```

This has to print nothing. If it names a file, stop and commit that file first, because the steps below could not tell your edit from the update. Other uncommitted changes can stay.

## 2. Update

```sh
sh <kit>/update.sh .
git commit -m "Update Leftlane" -- $(files)
```

If `update.sh` stops with an error, do not commit and do not run it again. Go to 3. Otherwise read the commit and run `sh scripts/check.sh`. New files of the version are not in it: compare with section 2 of [SETUP.md](SETUP.md).

## 3. Take it back

Not committed yet, for example because `update.sh` stopped halfway:

```sh
git restore -- $(git diff --name-only -- $(files))
```

Committed:

```sh
update=$(git log -1 --format=%H -- .agents/installed)
git revert --no-edit "$update"
```

`git revert` changes nothing and says so if a file it needs has uncommitted edits, or if anything is staged. Commit or unstage that first. If a later commit changed the same lines, it stops with a conflict: `git revert --abort` brings you back. It works the same after the update was merged into the default branch, on a new branch from there.

Then the parts that git does not bring back:

```sh
git config core.hooksPath || cp -p .githooks/* "$(git rev-parse --git-path hooks)/"
```

## 4. See that it is back

```sh
git diff --stat "$update~1" HEAD -- $(git show "$update~1:.agents/installed" | sed 1d | cut -d' ' -f2-) .agents/installed
sh scripts/check.sh
```

The first one prints nothing if contents, executable bits and `.agents/installed` are the same as before.

## What you restore yourself

`update.sh` does not change any of these, and taking the update back does not either. Write down the old value before you change one for a new version.

| Where | What |
|:--|:--|
| Each clone on each machine | the active hook in `.git/hooks`, see 3. A path in `core.hooksPath` |
| Each machine | the version of each agent, its trust in this folder, your own settings such as `~/.claude/settings.json`, `bubblewrap` and `socat`, a schedule for `upkeep.sh` |
| GitHub | the rules for the default branch, required checks and approvals, secrets and environments, Dependabot, auto-merge |

`upgrade.test.sh` runs the commands of this page, from 0.1.0 to the version here. Not tested: a squash merge, and everything in this table except the hook in `.git/hooks`.
