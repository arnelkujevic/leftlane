#!/bin/sh
# Prints the executable selected by LEFTLANE_CLI or the clone-local verified pin.
candidate=${1:-${LEFTLANE_CLI:-}}
if [ -n "$candidate" ]; then
  case $candidate in /*) ;; *) echo "leftlane CLI needs an absolute path" >&2; exit 2 ;; esac
  [ -f "$candidate" ] && [ -x "$candidate" ] || { echo "leftlane CLI is missing or not executable" >&2; exit 2; }
  printf '%s\n' "$candidate"
  exit 0
fi

pin=$(git rev-parse --git-path agent-cli 2>/dev/null) || exit 1
[ -e "$pin" ] || [ -L "$pin" ] || exit 1
[ -f "$pin" ] && [ ! -L "$pin" ] || { echo "invalid pinned leftlane CLI" >&2; exit 2; }
{ IFS= read -r resolver && IFS= read -r store && IFS= read -r version && IFS= read -r manifest; } <"$pin" || {
  echo "invalid pinned leftlane CLI" >&2
  exit 2
}
for path in "$resolver" "$store" "$manifest"; do
  case $path in /*) ;; *) echo "invalid pinned leftlane CLI" >&2; exit 2 ;; esac
done
[ -x "$resolver" ] || { echo "pinned leftlane resolver is missing or not executable" >&2; exit 2; }
candidate=$("$resolver" dist resolve "$store" "$version" "$manifest") || {
  echo "pinned leftlane CLI is unavailable" >&2
  exit 2
}
case $candidate in /*) ;; *) echo "pinned leftlane CLI did not resolve to an absolute path" >&2; exit 2 ;; esac
[ -f "$candidate" ] && [ -x "$candidate" ] || { echo "pinned leftlane CLI is missing or not executable" >&2; exit 2; }
printf '%s\n' "$candidate"
