# Upgrade & Rollback

Run from the root of a configured project on a branch. `<kit>` is a local clone of the target Leftlane version.

## Packaged commands

With the three absolute paths from [packaged setup](setup.md#use-the-package-for-a-new-project) exported, the commands below resolve the native CLI for the kit's VERSION on each call. The kit is located relative to the shell script. A missing or mismatched pin stops the command. With all three variables unset, source-only kits keep their shell implementation.

The packaged updater prepares each replacement and its backup before changing the project. If interrupted, use the same kit to run rollback before retrying. Undo checks the entire list first. Copy any subsequent edits aside before restoring the expected files and retrying. A second undo reports there is no update left and exits nonzero.

## Update

```sh
sh <kit>/update.sh .
```

Replaces files unchanged since installation, preserves locally modified files, keeps deleted files deleted, and skips newly introduced files (compare with section 2 of [setup.md](setup.md) to adopt new files). Inspect `git diff`, run `sh scripts/check.sh`, and commit. Re-running is idempotent.

## Rollback

```sh
sh <kit>/update.sh --undo .
```

Restores every file replaced by the last update in this clone (preserving executable bits and `.agents/installed`), including `.git/hooks/pre-push` if unmodified. Refuses to overwrite files edited after the update and prints the backup location under `.git/leftlane-update-*`. After restoring, run `sh scripts/check.sh` and commit.

For rollbacks in another clone or after subsequent updates, inspect the update commit with `git show --stat <commit>` and use `git revert <commit>` if it contains only the update.

## Manual state

`update.sh` never modifies host or GitHub configuration. Record prior values before changing:

| Scope | Items |
| --- | --- |
| Local clone | Custom hooks in `.git/hooks` or `core.hooksPath` |
| Host machine | Client versions, trusted folders, user-level settings (`~/.claude/settings.json`), `bubblewrap`/`socat`, cron schedules |
| GitHub | Branch rulesets, required checks/approvals, environments/secrets, Dependabot, auto-merge |

Verified end-to-end from `v0.1.0` to HEAD by `go test ./acceptance -run '^TestUpgrade' -count=1` (excluding `git revert` and the manual state table above).

## Offline CLI rollback

For the optional [offline package](setup.md#optional-offline-cli-package), keep the previous version and its independent checksum file. Install the next version beside it. Check the returned executable before changing the version and pin used by the caller. There is no global active version.

To roll back from any directory, use an independently verified CLI at `resolver` and absolute paths. The original build directory is unnecessary.

```sh
previous=$("$resolver" dist resolve "$store" "$old_version" "$old_pin") || exit 1
test "$("$previous" version)" = "$old_version" || exit 1
```

Select that previous version and pin again. A failed or interrupted copy cannot replace the old executable. Unpublished `.install-*` files are ignored. If a binary is missing or modified, keep the edited file and reinstall the original verified package in a fresh private directory. For a version or platform mismatch, obtain the matching native build and its trusted checksum before retrying.

## Release candidate dry run

From a clean checkout, stage and verify a reproducible candidate in a temporary directory without creating tags, releases, uploads, or persistent files:

```sh
go run ./cmd/leftlane release --dry-run
```

This refuses dirty worktrees, mismatched `VERSION` or revision flags, and tampered checksums, and prints the JSON manifest (`version`, `revision`, `artifact`, `size_bytes`, `sha256`, `go_version`, `dry_run`, `build_ms`). Publication remains a separate operator-authorized step.

### Switch a local hook pin

The [hook pin](setup.md#pin-the-packaged-hooks) is separate from the kit
environment. After resolving the new binary, save the old four-line file
outside the checkout. Prepare a new file beside the pin with the verified
resolver, store, new version and matching trusted manifest on separate lines.
Rename it over the pin, then run the stop check. Restore the saved pin to
roll back and keep both installed versions until verification finishes.
