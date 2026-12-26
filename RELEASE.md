# Check a release

Before you publish, this says if the version, the commit and the evidence belong together:

```sh
sh release-check.sh 0.3.0 <commit> <evidence.tsv>
```

It needs no network, changes nothing and creates no tag. Publishing is a decision a person makes afterwards.

It looks at the files of that commit:

- `VERSION` is the version.
- The newest entry in `CHANGELOG.md` is the version, with a date and a text. Nothing is left under "Unreleased".
- `snapshot.sh` writes the version into a new installation.
- The evidence has one passed row for each gate that `SCORECARD.md` names, for exactly this commit. The names of the gates are in the script too: a new version of the scorecard with other gates needs a change in both.

It lists everything that does not fit, with the file or the field, and exits 1.

## The evidence

A text file with one line for each check and a tab between the fields. Keep it outside the commit, because the commit cannot hold its own number.

| Field | What |
|:--|:--|
| check | the ID from the scorecard, such as `G2` |
| revision | the full number of the tested commit |
| environment | system, agent and versions |
| command | what was run, or the steps |
| expected | what had to happen |
| observed | the output, or where it is kept |
| status | `Pass`, `Fail`, `Unknown` or `Stale` |

A row with other fields or an unknown ID is an error, so that a failed one cannot get lost. Write `Unknown` for what nobody tried. Evidence from another commit does not count, also if only a text changed since: run it again.

The check reads what the row says. It cannot know if that is true, or if the output that a row points to exists. A person has to look at that. It prints the score of the scorecard, but does not refuse a low one.
