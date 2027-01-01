#!/bin/sh
# Installs 0.1.0 in a small project, updates it to this version, and takes that back with the
# commands from UPGRADE.md.
#
# Needs the tag v0.1.0. A clone without tags gets that one from origin.
here=$(cd "$(dirname "$0")/.." && pwd)
. "$here/tests/hook-project"
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
old=2c2b3b02c366e27e69f1351d035f547bd295abf7
git -C "$here" cat-file -e "$old^{commit}" 2>/dev/null || git -C "$here" fetch -q --depth 1 origin "$old" || { echo "WRONG version 0.1.0 is not here, and origin does not give it"; exit 1; }
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
bad=0 package= legacy=
want() { if eval "$2"; then echo "ok    $1"; else echo "WRONG $1"; cat "$tmp/out"; bad=1; fi; }

mkdir "$tmp/old"; git -C "$here" archive "$old" | tar -xf - -C "$tmp/old"
kit=$tmp/new; mkdir "$kit"
(cd "$here" && cp -Rp VERSION leftlane leftlane.json leftlane.pin update.sh snapshot.sh scripts .githooks .agents .github .claude .codex .gemini opencode.json "$kit/")

# A failed hash must not turn a partial list into the baseline for the next update.
project="$tmp/project with spaces"
mkdir -p "$project/.agents" "$tmp/hash-bin"
cat >"$tmp/hash-bin/git" <<'G'
#!/bin/sh
if [ "$1" = hash-object ]; then
  echo run >>"$calls"
  case $fault in
    fail) exit 1 ;;
    short) exit 0 ;;
    invalid) echo broken; exit 0 ;;
    extra) "$real_git" "$@" && echo extra; exit ;;
  esac
fi
exec "$real_git" "$@"
G
chmod +x "$tmp/hash-bin/git"
real_git=$(command -v git) calls=$tmp/hashes
export real_git calls
snapshot() {
  : >"$calls"
  PATH="$tmp/hash-bin:$PATH" fault=$1 sh "$kit/snapshot.sh" "$project" >"$tmp/out" 2>&1
  code=$?
}
list=$project/.agents/installed
echo "Leftlane $(cat "$kit/VERSION")" >"$tmp/expected"
snapshot ok
want "empty installation needs no hashes" '[ "$code" = 0 ] && [ ! -s "$calls" ] && cmp -s "$list" "$tmp/expected"'
mkdir "$project/scripts"; echo edited >"$project/scripts/agent"
echo "$(git hash-object --no-filters "$kit/scripts/agent") scripts/agent" >>"$tmp/expected"
snapshot ok
want "one edited file records the kit hash" '[ "$code" = 0 ] && cmp -s "$list" "$tmp/expected"'
for fault in fail short invalid extra; do
  cp "$tmp/expected" "$list"
  snapshot "$fault"
  want "hash output $fault preserves the previous list" '[ "$code" != 0 ] && cmp -s "$list" "$tmp/expected" && [ -z "$(find "$project/.agents" -name "installed.*")" ]'
done
cp -Rp "$kit/." "$project/"
snapshot ok
want "one hash batch for a full installation" '[ "$code" = 0 ] && [ "$(wc -l <"$calls")" -eq 1 ] && [ "$(wc -l <"$list")" -gt 2 ]'
if command -v go >/dev/null && [ -f "$here/go.mod" ]; then
  go_bin="$tmp/leftlane-snap"
  (cd "$here" && GOPROXY=off CGO_ENABLED=0 go build -trimpath -o "$go_bin" ./cmd/leftlane) >"$tmp/out" 2>&1
  code=$?
  want "Go CLI builds for snapshot parity check" '[ "$code" = 0 ] && [ -x "$go_bin" ]'
  if [ "$code" = 0 ]; then
    # Build and stage on the kit side. The two versions share no mutable executable.
    offline() (
      set -eu
      cd "$here"
      version=$(cat VERSION)
      GOPROXY=off CGO_ENABLED=0 go build -trimpath \
        -ldflags '-X github.com/arnelkujevic/leftlane/internal/cli.Version=0.0.1' -o "$tmp/previous" ./cmd/leftlane
      first=$("$tmp/previous" dist stage "$tmp")
      next=$("$go_bin" dist stage "$tmp")
      cp "$first/SHA256SUMS" "$tmp/old.pin"
      cp "$next/SHA256SUMS" "$tmp/new.pin"
      store="$tmp/private store"
      mkdir "$store" "$tmp/offline"
      printf '#!/bin/sh\necho called >"$TRAP_FILE"\nexit 1\n' >"$tmp/offline/leftlane"
      chmod +x "$tmp/offline/leftlane"
      export TRAP_FILE="$tmp/untrusted"
      cd "$tmp"
      set -- "$first"/leftlane-*
      installer=$1
      set -- "$next"/leftlane-*
      update=$1
      for tool in go perl jq; do
        printf '#!/bin/sh\necho %s >>"$HITS"\nexit 99\n' "$tool" >"$tmp/offline/$tool"
        chmod +x "$tmp/offline/$tool"
      done
      export HITS="$tmp/runtime-hits"
      mkdir "$tmp/tools" "$tmp/copied" "$tmp/copied/scripts"
      for tool in git dirname sh; do
        ln -s "$(command -v "$tool")" "$tmp/tools/$tool"
      done
      git -C "$tmp/copied" init -q -b main
      cp -p "$here/scripts/stop.sh" "$tmp/copied/scripts/"
      cp -p "$here/.githooks/pre-push" "$tmp/copied/.git/hooks/"
      printf 'echo run >>.git/count\n' >"$tmp/copied/scripts/check.sh"
      (cd "$tmp/copied" && hook_project pinned)
      echo true >"$tmp/copied/scripts/try.sh"
      git -C "$tmp/copied" add scripts leftlane leftlane.json leftlane.pin
      git -C "$tmp/copied" commit -qm base
      export PATH="$tmp/offline"
      old_bin=$("$installer" dist install "$first" "$store" 0.0.1 "$tmp/old.pin")
      [ "$("$old_bin" version)" = 0.0.1 ]
      new_bin=$("$update" dist install "$next" "$store" "$version" "$tmp/new.pin")
      cd "$tmp/offline"
      selected=$("$old_bin" dist resolve "$store" "$version" "$tmp/new.pin")
      [ "$selected" = "$new_bin" ] && [ "$("$selected" version)" = "$version" ] || exit 1
      (
        cd "$tmp/copied"
        export PATH="$PATH:$tmp/tools"
        printf '%s\n' "$old_bin" "$store" "$version" "$tmp/new.pin" >.git/agent-cli
        echo '{}' | sh scripts/stop.sh >.git/result
        [ ! -s .git/result ]
        read -r ran <.git/count
        [ "$ran" = run ]
        .git/hooks/pre-push origin unused </dev/null
        printf '/missing/resolver\n' >.git/agent-cli
        if .git/hooks/pre-push origin unused </dev/null 2>.git/error; then exit 1; fi
        while read -r reason; do case $reason in *agent-cli*) break ;; esac; done <.git/error
        case $reason in *agent-cli*) ;; *) exit 1 ;; esac
      )
      if "$update" dist install "$first" "$store" 0.0.1 "$tmp/old.pin"; then exit 1; fi
      printf 'local edit\n' >"$new_bin"
      if "$old_bin" dist resolve "$store" "$version" "$tmp/new.pin"; then exit 1; fi
      if "$update" dist install "$next" "$store" "$version" "$tmp/new.pin"; then exit 1; fi
      read -r edit <"$new_bin"
      [ "$edit" = "local edit" ]
      restored=$("$old_bin" dist resolve "$store" 0.0.1 "$tmp/old.pin")
      [ "$restored" = "$old_bin" ] && [ "$("$restored" version)" = 0.0.1 ] && [ ! -e "$TRAP_FILE" ] && [ ! -e "$HITS" ]
    )
    offline >"$tmp/out" 2>&1
    code=$?
    want "offline install, pinned hooks and rollback avoid Go, Perl, jq and untrusted CLI lookup" '[ "$code" = 0 ] && grep -q "version mismatch" "$tmp/out" && grep -q "previous pin" "$tmp/out"'

    sh "$kit/snapshot.sh" --print "$project" >"$tmp/snap.sh" 2>"$tmp/out"
    (cd "$tmp" && "$go_bin" snapshot --kit "$kit" --print "$project") >"$tmp/snap.go" 2>"$tmp/out"
    code=$?
    want "Go snapshot --print matches snapshot.sh byte-for-byte from unrelated dir" '[ "$code" = 0 ] && cmp -s "$tmp/snap.sh" "$tmp/snap.go"'
    for fault in fail short invalid extra; do
      cp "$tmp/snap.sh" "$list"
      (cd "$tmp" && PATH="$tmp/hash-bin:$PATH" FAULT="$fault" fault="$fault" "$go_bin" snapshot --kit "$kit" "$project") >"$tmp/out" 2>&1
      code=$?
      want "Go snapshot hash fault $fault preserves installed list" '[ "$code" != 0 ] && cmp -s "$list" "$tmp/snap.sh" && [ -z "$(find "$project/.agents" -name "installed.*")" ]'
    done
    # Keep the packaged kit separate from the caller and the project.
    package=$("$go_bin" dist stage "$tmp") || exit 1
    mkdir "$tmp/store" || exit 1
    cp "$package/SHA256SUMS" "$tmp/pin"
    "$go_bin" dist install "$package" "$tmp/store" "$(cat "$kit/VERSION")" "$tmp/pin" >/dev/null || exit 1
    packaged() (
      export LEFTLANE_RESOLVER="$go_bin" LEFTLANE_STORE="$tmp/store" LEFTLANE_PIN="$tmp/pin"
      "$@"
    )
    fresh="$tmp/fresh project"
    mkdir -p "$fresh/scripts"
    echo mine >"$fresh/scripts/check.sh"
    : >"$calls"
    (cd "$tmp" && PATH="$tmp/hash-bin:$PATH" fault=ok "$go_bin" setup --kit "$kit" "$fresh") >"$tmp/out" 2>&1
    code=$?
    want "setup copies defaults in one batch and keeps project checks" '[ "$code" = 0 ] && [ "$(wc -l <"$calls")" = 1 ] && grep -qx mine "$fresh/scripts/check.sh" && cmp -s "$fresh/scripts/agent" "$kit/scripts/agent" && [ ! -e "$fresh/.claude" ]'
    (cd "$tmp" && packaged sh "$kit/snapshot.sh" --print "$fresh") >"$tmp/out" 2>&1
    want "packaged snapshot finds the matching kit from another directory" 'cmp -s "$fresh/.agents/installed" "$tmp/out"'
    git -C "$fresh" init -q
    : >"$calls"
    (cd "$tmp" && PATH="$tmp/hash-bin:$PATH" fault=ok packaged sh "$kit/update.sh" "$fresh") >"$tmp/out" 2>&1
    code=$?
    want "packaged update uses one hash batch" '[ "$code" = 0 ] && [ "$(wc -l <"$calls")" = 1 ]'
    for script in snapshot update; do
      (export LEFTLANE_RESOLVER="$go_bin" LEFTLANE_STORE="$tmp/store" LEFTLANE_PIN="$tmp/missing"
       sh "$kit/$script.sh" "$fresh") >"$tmp/out" 2>&1
      code=$?
      want "$script refuses a missing pin without fallback" '[ "$code" != 0 ] && grep -q "previous pin" "$tmp/out"'
    done
    mv "$fresh/scripts/limit" "$tmp/outside"
    ln -s ../../outside "$fresh/scripts/limit"
    echo '# update' >>"$kit/scripts/limit"
    for runner in sh 'packaged sh'; do
      $runner "$kit/update.sh" "$fresh" >"$tmp/out" 2>&1
      code=$?
      want "$runner refuses to update through an external link" '[ "$code" != 0 ] && cmp -s "$tmp/outside" "$here/scripts/limit"'
    done
    cp -p "$here/scripts/limit" "$kit/scripts/limit"
  fi
fi

# The commands of UPGRADE.md, as they stand there, in a shell of their own
page() { K=$kit awk -v s="## $1" '/^## / {on = $0 == s} on && /^```/ {f = !f; next} on && f {
  line = $0
  while ((i = index(line, "<kit>"))) { printf "%s%s", substr(line, 1, i-1), ENVIRON["K"]; line = substr(line, i+5) }
  print line
}' "$here/docs/upgrade.md"; }
page "Update" >"$tmp/update"; page "Rollback" >"$tmp/undo"
for f in update undo; do [ -s "$tmp/$f" ] || { echo "WRONG UPGRADE.md does not say how: $f"; bad=1; }; done
go() {
  if [ -n "$package" ] && [ -z "$legacy" ]; then packaged sh "$tmp/$1"; else sh "$tmp/$1"; fi >"$tmp/out" 2>&1
  code=$?
}

# Section 2 of SETUP.md, with 0.1.0
git init -q --bare -b main "$tmp/remote.git"
git init -q -b main "$tmp/p"; cd "$tmp/p" || exit 2
git remote add origin "$tmp/remote.git"
mkdir -p scripts .github/ISSUE_TEMPLATE
for f in limit stop.sh agent land.sh upkeep.sh; do cp -p "$tmp/old/scripts/$f" scripts/; done
cp -Rp "$tmp/old/.githooks" "$tmp/old/.agents" "$tmp/old/.claude" "$tmp/old/.codex" "$tmp/old/.gemini" "$tmp/old/opencode.json" .
for f in task bug epic; do cp -p "$tmp/old/.github/ISSUE_TEMPLATE/$f.yml" .github/ISSUE_TEMPLATE/; done
sh "$tmp/old/snapshot.sh" .
echo 'grep -q right app.txt && echo "1 passed"' >scripts/check.sh
echo right >app.txt; echo notes >notes.txt; echo .gemini/ >.gitignore # a file of the kit that git does not see
echo '# mine' >>scripts/agent
rm opencode.json
git add -A; git add -f .gemini/settings.json; git commit -qm "Set up with 0.1.0"
cp -p .githooks/* .git/hooks/; git push -q origin main; git remote set-head origin -a >/dev/null
git checkout -q -b update; git commit -q --allow-empty -m "Something to push"
before=$(git rev-parse HEAD)
all_files() { find . -path ./.git -prune -o -type f -print | sort | while read -r f; do [ -x "$f" ] && x=x || x=-; echo "$x $(git hash-object --no-filters "$f") $f"; done; }
all_files >"$tmp/before"
works() { # the project check, and the active hook still refuses main and lets a branch through
  sh scripts/check.sh >"$tmp/out" 2>&1 && git push -q origin HEAD:refs/heads/try-$1 >>"$tmp/out" 2>&1 &&
    ! git push -q origin HEAD:main >>"$tmp/out" 2>&1
}
want "0.1.0 works" 'works a'

# What update.sh does, twice. The new kit has one more file, which 0.1.0 did not list
echo edit >>notes.txt; echo staged >new.txt; git add new.txt; all_files >"$tmp/before"
go update; cp "$tmp/out" "$tmp/first"
want "unchanged file: replaced" '[ $code = 0 ] && grep -qx "updated  scripts/stop.sh" "$tmp/out" && cmp -s scripts/stop.sh "$kit/scripts/stop.sh"'
want "changed file: kept" 'grep -q "^kept     scripts/agent " "$tmp/out" && tail -n 1 scripts/agent | grep -qx "# mine"'
want "deleted file: stays deleted and leaves the list" '[ ! -e opencode.json ] && ! grep -q opencode .agents/installed'
want "new file: not added" '[ -f "$kit/.github/PULL_REQUEST_TEMPLATE.md" ] && [ ! -e .github/PULL_REQUEST_TEMPLATE.md ] && ! grep -q PULL_REQUEST .agents/installed'
want "the list has the new version" '[ "$(head -n 1 .agents/installed)" = "Leftlane $(cat "$kit/VERSION")" ]'
all_files >"$tmp/once"; go update; all_files >"$tmp/twice"
want "a second time: nothing changes" '[ $code = 0 ] && cmp -s "$tmp/once" "$tmp/twice" && ! grep -q ^updated "$tmp/out" && grep -q "^kept     scripts/agent " "$tmp/out"'

# Taking it back
back() { all_files | cmp -s - "$tmp/before"; }
echo "# mine" >>scripts/land.sh; all_files >"$tmp/edited"; go undo
want "back: a file edited after the update is named, nothing changes" '[ $code != 0 ] && grep -qx "changed since the update: scripts/land.sh" "$tmp/out" && cmp -s "$(sed -n "s/.* are in \(.*\)\. Copy yours.*/\1/p" "$tmp/out")/scripts/land.sh" "$tmp/old/scripts/land.sh" && all_files | cmp -s - "$tmp/edited"'
cp -p "$kit/scripts/land.sh" scripts/land.sh; rm scripts/limit; all_files >"$tmp/edited"; go undo
want "back: so is a file deleted after it" '[ $code != 0 ] && grep -qx "changed since the update: scripts/limit" "$tmp/out" && all_files | cmp -s - "$tmp/edited"'
cp -p "$kit/scripts/limit" scripts/limit; go undo
want "back: every file, its executable bit and the list are as before, other changes stay" '[ $code = 0 ] && back && [ "$(git diff --cached --name-only)" = new.txt ] && [ "$(git diff --name-only)" = notes.txt ]'
go undo
want "back: a second time there is nothing to take back" '[ $code != 0 ] && back'
chmod -x scripts/stop.sh; all_files >"$tmp/before"; go update; go undo
want "back: also the executable bit that you took away" 'back'
chmod +x scripts/stop.sh; all_files >"$tmp/before"

# An update with a broken hook, committed and in use
cp -p "$kit/.githooks/pre-push" "$tmp/good"; printf '#!/bin/sh\nif then\n' >"$tmp/broken"; cat "$tmp/broken" >"$kit/.githooks/pre-push"
go update; git add scripts .githooks .agents .claude .codex .github; git commit -qm "Update Leftlane, and more"; cp -p .githooks/* .git/hooks/
want "the broken hook is active: no branch goes through" '! works b'
head=$(git rev-parse HEAD); go undo
want "back after a commit: the files are as before, the commit stays" '[ $code = 0 ] && back && [ "$(git rev-parse HEAD)" = "$head" ] && [ -f new.txt ]'
git add scripts .githooks .agents .claude .codex .github; git commit -qm "Take the update back"
want "the same content and modes in git" 'git diff --quiet "$before" HEAD -- . ":!new.txt" && [ -z "$(git diff --summary "$before" HEAD -- . ":!new.txt")" ]'
want "the hook that git runs is the old one again, and works" 'cmp -s .git/hooks/pre-push .githooks/pre-push && works d'
cat "$tmp/good" >"$kit/.githooks/pre-push"

# What is yours stays
echo "echo my hook" >.git/hooks/pre-push; echo "my own" >scripts/stop.sh.new; mv scripts/limit limit; ln -s ../limit scripts/limit
all_files >"$tmp/before"; go update
want "a link stays a link, and its file is updated" '[ $code = 0 ] && [ -L scripts/limit ] && cmp -s limit "$kit/scripts/limit"'
go undo
want "back: a hook of your own stays and is named, so do links and other files" '[ $code = 0 ] && back && [ -L scripts/limit ] && grep -qx "echo my hook" .git/hooks/pre-push && grep -q "^yours    .*/hooks/pre-push" "$tmp/out"'
rm scripts/limit scripts/stop.sh.new; mv limit scripts/limit; cp -p .githooks/pre-push .git/hooks/

# On a branch without the update
all_files >"$tmp/before"; git add -A; git commit -qm "All"; git checkout -q -b with; go update; git add -A; git commit -qm "Update"; git checkout -q update; go undo
want "on another branch there is nothing to do, and nothing is forgotten" '[ $code != 0 ] && back && git checkout -q with && go undo && [ $code = 0 ] && back'
git checkout -q -f update

# An update that breaks off: cp has no space for the third new file
mkdir "$tmp/bin"
cat >"$tmp/bin/cp" <<C
#!/bin/sh
case \$2 in $kit/*) echo x >>"$tmp/copies"; [ "\$(grep -c x "$tmp/copies")" -lt 3 ] || { : >"\$3"; echo "cp: no space left on device" >&2; exit 1; } ;; esac
PATH=\${PATH#*:} exec cp "\$@"
C
chmod +x "$tmp/bin/cp"
all_files >"$tmp/before"; PATH=$tmp/bin:$PATH; legacy=1 go update; PATH=${PATH#*:}
want "an update that breaks off says so, and is half done" '[ $code != 0 ] && [ "$(grep -c ^updated "$tmp/out")" = 2 ] && grep -q "take it back: .*--undo" "$tmp/out" && head -n 1 .agents/installed | grep -q "0\.1\.0" && ! back'
all_files >"$tmp/half"; go update
want "another update is refused until then" '[ $code != 0 ] && grep -q "take it back first" "$tmp/out" && all_files | cmp -s - "$tmp/half"'
echo "# mine" >>scripts/limit; go undo; [ $code = 0 ] || cp -p "$(sed -n "s/.* are in \(.*\)\. Copy yours.*/\1/p" "$tmp/out")/scripts/limit" scripts/limit
go undo
want "it is taken back, also after an edit in between" '[ $code = 0 ] && back'
go update
want "and then works as if nothing had been" '[ $code = 0 ] && cmp -s "$tmp/out" "$tmp/first"'

# Two projects in folders of one repository
git init -q -b main "$tmp/mono"; mkdir -p "$tmp/mono/a/b" "$tmp/mono/a-b"
for d in a/b a-b; do git archive "$before" | tar -xf - -C "$tmp/mono/$d"; done
cd "$tmp/mono/a-b" || exit 2; git add ..; git commit -qm base; all_files >"$tmp/before"; go update
cd ../a/b || exit 2; go update; go undo
want "back in a folder of the repository" '[ $code = 0 ] && back'
cd ../../a-b || exit 2; go undo
want "and in the other one" '[ $code = 0 ] && back && [ -z "$(git status --porcelain ..)" ]'
exit $bad
