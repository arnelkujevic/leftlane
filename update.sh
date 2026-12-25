#!/bin/sh
# Updates unchanged Leftlane defaults in a project while keeping project edits.
#
#   sh update.sh <project>    updates unchanged files from this kit and refreshes .agents/installed
#
usage() { sed -n '2,4s/^# \{0,1\}//p' "$0"; exit 2; }
[ -n "$1" ] || usage
here=$(cd "$(dirname "$0")" && pwd) || exit 2
project=$(cd "$1" && pwd) || exit 2
[ -f "$project/.agents/installed" ] || usage

sed 1d "$project/.agents/installed" | while read -r hash path; do
  [ -n "$path" ] || continue
  [ -f "$here/$path" ] && [ -f "$project/$path" ] || continue
  cur=$(git hash-object --no-filters "$project/$path") || exit 1
  if [ "$cur" = "$hash" ]; then
    new=$(git hash-object --no-filters "$here/$path") || exit 1
    if [ "$new" != "$cur" ]; then
      cp -p "$here/$path" "$project/$path" || exit 1
      echo "updated  $path"
    else
      echo "same     $path"
    fi
  else
    echo "kept     $path (changed by this project)"
  fi
done || exit $?
sh "$here/snapshot.sh" "$project"
