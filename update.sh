#!/bin/sh
usage() {
  cat <<'E'
Updates unchanged Leftlane defaults in a project while keeping project edits.

  sh update.sh <project>           updates unchanged files from this kit and refreshes .agents/installed
  sh update.sh --undo <project>    puts back what the last update replaced in this clone, or changes nothing

The replaced files are kept in the .git folder until then. UPGRADE.md says what is not in there.
E
  exit 2
}
undo=''
[ "$1" != --undo ] || { undo=1; shift; }
[ -n "$1" ] || usage
here=$(cd "$(dirname "$0")" && pwd) || exit 2
project=$(cd "$1" && pwd) || exit 2
[ -f "$project/.agents/installed" ] || usage
git_dir=$(git -C "$project" rev-parse --absolute-git-dir) || exit 2
# One for each project in the repository, so its name has the hash of the folder. In it: list, with the
# old hash, the new hash and the path of each file, old/ with the files, and unfinished until the update is through
save=$git_dir/leftlane-update-$(git -C "$project" rev-parse --show-prefix | git hash-object --stdin | cut -c1-12)

hash_of() { git hash-object --no-filters "$1"; }
put() ( # in one step, so that a full disk leaves the old file. A link stays one
  [ ! -L "$2" ] || { cp -p "$1" "$2"; exit; }
  new=$(mktemp "$2.XXXXXX") || exit 1
  cp -p "$1" "$new" && mv -f "$new" "$2" || { rm -f "$new"; exit 1; }
)
drop() { rm -rf "$1.gone"; [ ! -d "$1" ] || { mv "$1" "$1.gone" && rm -rf "$1.gone"; }; }

if [ -n "$undo" ]; then
  [ -s "$save/list" ] || { echo "no update to take back in this clone"; exit 1; }
  while read -r old new path; do
    cur=$([ ! -f "$project/$path" ] || hash_of "$project/$path")
    [ "$cur" = "$old" ] || echo "$path" >&3
    [ "$new" = - ] || [ "$cur" = "$new" ] || [ "$cur" = "$old" ] || echo "changed since the update: $path"
  done <"$save/list" >"$save/changed" 3>"$save/replaced"
  if [ -s "$save/changed" ]; then
    cat "$save/changed"
    echo "Nothing was taken back. The files from before the update are in $save/old. Copy yours from there, or undo your edit, and run this again."
    exit 1
  fi
  [ -s "$save/replaced" ] || [ -f "$save/unfinished" ] || { echo "nothing to do, every file here is as before the update"; exit 1; }
  while read -r old new path; do
    put "$save/old/$path" "$project/$path" || exit 1
    echo "back     $path"
  done <"$save/list" || exit 1
  # The hook that git runs is a copy. It goes back too, but only if it is the one from the update
  if ! git -C "$project" config core.hooksPath >/dev/null; then
    hooks=$(cd "$project" && cd "$(git rev-parse --git-path hooks)" && pwd) &&
      while read -r old new path; do
        case $path in .githooks/*) ;; *) continue ;; esac
        active=$hooks/${path#.githooks/}
        [ -f "$active" ] || continue
        cur=$(hash_of "$active")
        if [ "$cur" = "$new" ]; then put "$save/old/$path" "$active" || exit 1; echo "back     $active"
        elif [ "$cur" != "$old" ]; then echo "yours    $active (not from Leftlane alone, look at it yourself)"; fi
      done <"$save/list"
  else echo "yours    core.hooksPath is set, look at the hooks there yourself"; fi
  drop "$save"
  exit 0
fi

[ ! -f "$save/unfinished" ] || { echo "the last update broke off, take it back first: sh $0 --undo $1"; exit 1; }
rm -rf "$save.new"; mkdir -p "$save.new/old" && : >"$save.new/unfinished" || exit 1
sed 1d "$project/.agents/installed" | while read -r hash path; do
  [ -n "$path" ] || continue
  [ -f "$here/$path" ] && [ -f "$project/$path" ] || continue
  cur=$(hash_of "$project/$path") || exit 1
  if [ "$cur" = "$hash" ]; then
    new=$(hash_of "$here/$path") || exit 1
    if [ "$new" != "$cur" ]; then
      mkdir -p "$(dirname "$save.new/old/$path")" && cp -p "$project/$path" "$save.new/old/$path" || exit 1
      echo "$cur $new $path" >>"$save.new/list"
    else
      echo "same     $path"
    fi
  else
    echo "kept     $path (changed by this project)"
  fi
done || exit 1
if [ -s "$save.new/list" ] || [ "$(head -n 1 "$project/.agents/installed")" != "Leftlane $(cat "$here/VERSION")" ]; then
  # The list of what is installed comes last. Its new hash is not known before it is written
  mkdir -p "$save.new/old/.agents" && cp -p "$project/.agents/installed" "$save.new/old/.agents/installed" &&
    echo "$(hash_of "$project/.agents/installed") - .agents/installed" >>"$save.new/list" &&
    drop "$save" && mv "$save.new" "$save" || exit 1
  while read -r _ new path; do
    [ "$new" != - ] || continue
    put "$here/$path" "$project/$path" || { echo "broke off, take it back: sh $0 --undo $1"; exit 1; }
    echo "updated  $path"
  done <"$save/list" || exit 1
  sh "$here/snapshot.sh" "$project" || exit 1
  new=$(hash_of "$project/.agents/installed") && sed "s/ - / $new /" "$save/list" >"$save/list.new" &&
    mv "$save/list.new" "$save/list" && rm "$save/unfinished"
else # nothing to replace, so what the last update kept stays
  rm -rf "$save.new"
  sh "$here/snapshot.sh" "$project"
fi
