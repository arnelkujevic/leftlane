#!/bin/sh
usage() {
  cat <<'EOF'
Writes down what the setup installed, so that a later version can tell your changes from its own.

  sh snapshot.sh <project>    writes .agents/installed. Commit it, and never edit it
  sh snapshot.sh --print <project>    prints the expected list without changing the project

First line: the version. Then the hash of each file as it is here, before the project changed
it, and its path. The hash is the one of git, so git cat-file -p <hash> shows the file here.
Only files that are copied. What is written for the project, such as scripts/check.sh, is its own.
EOF
  exit 2
}
# A configured kit must never silently fall back to another executable.
if [ -n "${LEFTLANE_RESOLVER+x}${LEFTLANE_STORE+x}${LEFTLANE_PIN+x}" ]; then
  for path in "$LEFTLANE_RESOLVER" "$LEFTLANE_STORE" "$LEFTLANE_PIN"; do
    case $path in /*) ;; *) echo "set absolute LEFTLANE_RESOLVER, LEFTLANE_STORE and LEFTLANE_PIN paths" >&2; exit 2 ;; esac
  done
  kit=$(CDPATH= cd -P "$(dirname "$0")" && pwd) || exit 2
  version=$(cat "$kit/VERSION") || exit 2
  cli=$("$LEFTLANE_RESOLVER" dist resolve "$LEFTLANE_STORE" "$version" "$LEFTLANE_PIN") || exit 1
  exec "$cli" snapshot "$@" --kit "$kit"
fi
print=''
if [ "$1" = --print ]; then print=1; shift; fi
[ -n "$1" ] || usage
project=$(cd "$1" && pwd) && cd "$(dirname "$0")" || exit 2
[ ! -L "$project/.agents" ] && [ -d "$project/.agents" ] || { echo "no .agents in $project, copy the files first"; exit 2; }
set --
# Shared with internal/snapshot. Keep this a literal list of kit-relative patterns.
inventory='
leftlane leftlane.pin leftlane.json
scripts/limit scripts/stop.sh scripts/agent scripts/land.sh scripts/upkeep.sh scripts/resolve-cli.sh .githooks/* .agents/*.md
  .github/PULL_REQUEST_TEMPLATE.md
  .github/workflows/copilot-setup-steps.yml .github/agents/maintainer.agent.md .github/copilot-instructions.md
  .github/ISSUE_TEMPLATE/task.yml .github/ISSUE_TEMPLATE/bug.yml .github/ISSUE_TEMPLATE/epic.yml
  .claude/settings.json .codex/config.toml .codex/hooks.json .codex/rules/* .gemini/settings.json opencode.json
'
for f in $inventory; do
  [ ! -f "$project/$f" ] || set -- "$@" "$f"
done

manifest() {
  version=$(cat VERSION) && [ -n "$version" ] && printf 'Leftlane %s\n' "$version" || return 1
  [ "$#" -gt 0 ] || return 0
  hashes=$(git hash-object --no-filters -- "$@") || return 1
  {
    for f do
      IFS= read -r hash || return 1
      case $hash in *[!0-9a-f]*) return 1 ;; esac
      case ${#hash} in 40|64) ;; *) return 1 ;; esac
      printf '%s %s\n' "$hash" "$f" || return 1
    done
    ! IFS= read -r extra
  } <<EOF
$hashes
EOF
}

if [ -n "$print" ]; then manifest "$@"; exit; fi
list=$project/.agents/installed
[ ! -d "$list" ] || exit 1
tmp=$(mktemp "$list.XXXXXXXX") || exit 1
trap 'rm -f "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
manifest "$@" >"$tmp" || { echo "cannot build $list, check the kit files and Git" >&2; exit 1; }
mv -f "$tmp" "$list"
