#!/bin/sh
# Writes down what the setup installed, so that a later version can tell your changes from its own.
#
#   sh snapshot.sh <project>    writes .agents/installed. Commit it, and never edit it
#
# First line: the version. Then the hash of each file as it is here, before the project changed
# it, and its path. The hash is the one of git, so git cat-file -p <hash> shows the file here.
# Only files that are copied. What is written for the project, such as scripts/check.sh, is its own.
[ -n "$1" ] || { sed -n '2,8s/^# \{0,1\}//p' "$0"; exit 2; }
project=$(cd "$1" && pwd) && cd "$(dirname "$0")" || exit 2
[ -d "$project/.agents" ] || { echo "no .agents in $project, copy the files first"; exit 2; }
{
  echo "Leftlane $(cat VERSION)"
  for f in scripts/limit scripts/stop.sh scripts/agent scripts/land.sh scripts/upkeep.sh .githooks/* .agents/*.md \
    .github/PULL_REQUEST_TEMPLATE.md \
    .github/ISSUE_TEMPLATE/task.yml .github/ISSUE_TEMPLATE/bug.yml .github/ISSUE_TEMPLATE/epic.yml \
    .claude/settings.json .codex/config.toml .codex/hooks.json .codex/rules/* .gemini/settings.json opencode.json; do
    [ ! -f "$project/$f" ] || echo "$(git hash-object --no-filters "$f") $f"
  done
} >"$project/.agents/installed"
