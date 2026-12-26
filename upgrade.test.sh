#!/bin/sh
# Installs 0.1.0 in a small project, updates it to this version, and takes that back with the
# commands from UPGRADE.md.
#
# Needs the tag v0.1.0. A clone without tags gets that one from origin.
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
old=2c2b3b02c366e27e69f1351d035f547bd295abf7
git -C "$here" cat-file -e "$old^{commit}" 2>/dev/null || git -C "$here" fetch -q --depth 1 origin "$old" || { echo "WRONG version 0.1.0 is not here, and origin does not give it"; exit 1; }
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "WRONG $1"; cat "$tmp/out"; bad=1; fi; }

mkdir "$tmp/old"; git -C "$here" archive "$old" | tar -xf - -C "$tmp/old"
kit=$tmp/new; mkdir "$kit"
(cd "$here" && cp -Rp VERSION update.sh snapshot.sh scripts .githooks .agents .github .claude .codex .gemini opencode.json "$kit/")
# The commands of one section of UPGRADE.md, the nth block
block() { awk -v s="## $1" -v n="$2" '/^## /{on = index($0, s) == 1} on && /^```/{f = !f; if (f) c++; next} on && f && c == n' "$here/UPGRADE.md" | K="$kit" perl -pe 's/<kit>/$ENV{K}/g'; }
for b in "1. 1" "2. 1" "3. 1" "3. 2" "3. 3" "4. 1"; do
  block ${b% *} ${b#* } >"$tmp/b${b%%.*}${b#* }"
  [ -s "$tmp/b${b%%.*}${b#* }" ] || { echo "WRONG UPGRADE.md has no block $b"; bad=1; }
done
do_() { for b; do cat "$tmp/b$b"; done >"$tmp/do"; (cat "$tmp/b11" | sed 1q; cat "$tmp/do") >"$tmp/run"; sh "$tmp/run" >"$tmp/out" 2>&1; }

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
echo right >app.txt; echo notes >notes.txt
echo '# mine' >>scripts/agent
git rm -q --cached opencode.json 2>/dev/null; rm opencode.json
git add -A; git commit -qm "Set up with 0.1.0"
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
echo edit >>notes.txt
do_ 11
want "before: nothing is in the way, although notes.txt is changed" '[ ! -s "$tmp/out" ]'
sh "$kit/update.sh" . >"$tmp/out" 2>&1; cp "$tmp/out" "$tmp/first"
want "unchanged file: replaced" 'grep -qx "updated  scripts/stop.sh" "$tmp/out" && cmp -s scripts/stop.sh "$kit/scripts/stop.sh"'
want "changed file: kept" 'grep -q "^kept     scripts/agent " "$tmp/out" && tail -n 1 scripts/agent | grep -qx "# mine"'
want "deleted file: stays deleted and leaves the list" '[ ! -e opencode.json ] && ! grep -q opencode .agents/installed'
want "new file: not added" '[ -f "$kit/.github/PULL_REQUEST_TEMPLATE.md" ] && [ ! -e .github/PULL_REQUEST_TEMPLATE.md ] && ! grep -q PULL_REQUEST .agents/installed'
want "the list has the new version" '[ "$(head -n 1 .agents/installed)" = "Leftlane $(cat "$kit/VERSION")" ]'
all_files >"$tmp/once"
sh "$kit/update.sh" . >"$tmp/out" 2>&1; all_files >"$tmp/twice"
want "a second time: nothing changes" 'cmp -s "$tmp/once" "$tmp/twice" && ! grep -q ^updated "$tmp/out" && grep -q "^kept     scripts/agent " "$tmp/out"'
do_ 31
echo notes >"$tmp/notes"; echo edit >>"$tmp/notes"
want "not committed: taken back, notes.txt keeps its edit" 'git diff --quiet HEAD -- . ":!notes.txt" && cmp -s notes.txt "$tmp/notes" && [ -z "$(git ls-files -o)" ]'

# An uncommitted edit in a file of the kit
echo "# wip" >>scripts/land.sh; all_files >"$tmp/wip"
do_ 11
want "before: an uncommitted edit in a file of the kit is named" 'grep -q "scripts/land.sh" "$tmp/out"'
git checkout -q -- scripts/land.sh

# An update with a hook that is broken. Everything is committed, then used
printf '#!/bin/sh\nif then\n' >"$tmp/broken"; cp -p "$kit/.githooks/pre-push" "$tmp/good"; cat "$tmp/broken" >"$kit/.githooks/pre-push"
do_ 21
want "update: the commit holds only files of the kit" '[ "$(git log -1 --format=%s)" = "Update Leftlane" ] && ! git show --format= --name-only | grep -Ev "^(scripts/(limit|stop\.sh|agent|land\.sh|upkeep\.sh)|\.(agents|githooks|github|claude|codex|gemini)/.*)$" && cmp -s notes.txt "$tmp/notes"'
cp -p .githooks/* .git/hooks/
want "the broken hook is active: no branch goes through" '! works b'
update=$(git rev-parse HEAD)
git checkout -q -b merged "$before"; git merge -q --no-ff -m "Merge the update" update; head=$(git rev-parse HEAD)

# Taking it back refuses first, and changes nothing
echo "# wip" >>scripts/land.sh; all_files >"$tmp/wip"
do_ 32
want "back: an uncommitted edit in the way is refused, nothing changes" '[ "$(git rev-parse HEAD)" = "$head" ] && all_files | cmp -s - "$tmp/wip" && grep -q "scripts/land.sh" "$tmp/out"'
git checkout -q -- scripts/land.sh
git add notes.txt; all_files >"$tmp/wip"
do_ 32
want "back: something staged is refused, nothing changes" '[ "$(git rev-parse HEAD)" = "$head" ] && all_files | cmp -s - "$tmp/wip" && [ "$(git diff --cached --name-only)" = notes.txt ]'
git reset -q
echo "echo mine" >scripts/stop.sh; git commit -qm "A later change" scripts/stop.sh; all_files >"$tmp/wip"
do_ 32
want "back: a later change to the same file stops it" 'git rev-parse -q --verify REVERT_HEAD >/dev/null && grep -qi conflict "$tmp/out"'
git revert --abort
want "and --abort brings everything back" 'all_files | cmp -s - "$tmp/wip" && git diff --quiet HEAD -- . ":!notes.txt"'
git reset -q --keep "$head"

do_ 32
want "back: every file, its executable bit and the list are as before" '[ "$(git rev-parse HEAD^{tree})" = "$(git rev-parse "$before^{tree}")" ]'
want "back: also on disk, and notes.txt keeps its edit" 'cmp -s notes.txt "$tmp/notes" && git diff --quiet HEAD -- . ":!notes.txt" && all_files | grep -v notes.txt >"$tmp/after" && grep -v notes.txt "$tmp/before" | cmp -s - "$tmp/after"'
want "the hook in .git is still the broken one" 'cmp -s .git/hooks/pre-push "$tmp/broken" && ! works c'
do_ 33
want "after the last command it works again" 'cmp -s .git/hooks/pre-push .githooks/pre-push && works d'
{ echo "update=$update"; sed 2d "$tmp/b41"; } >"$tmp/b0"; do_ 0
want "4 shows no difference" '[ ! -s "$tmp/out" ]'
git commit -q --allow-empty -m x; echo changed >>scripts/limit; chmod -x scripts/stop.sh; git commit -qam "Not the same"; do_ 0
want "4 shows a difference in content and mode" 'grep -q "scripts/limit" "$tmp/out" && grep -q "scripts/stop.sh" "$tmp/out"'
git reset -q --keep HEAD~2

# An update that stops halfway: cp fails at the third file
cat "$tmp/good" >"$kit/.githooks/pre-push"
all_files >"$tmp/before"; mkdir "$tmp/bin"
cat >"$tmp/bin/cp" <<C
#!/bin/sh
echo x >>"$tmp/copies"
[ "\$(grep -c x "$tmp/copies")" -lt 3 ] || { echo "cp: no space left on device" >&2; exit 1; }
PATH=\${PATH#*:} exec cp "\$@"
C
chmod +x "$tmp/bin/cp"
PATH=$tmp/bin:$PATH sh "$kit/update.sh" . >"$tmp/out" 2>&1; code=$?
want "an update that breaks off says so, and is half done" '[ $code != 0 ] && [ "$(grep -c ^updated "$tmp/out")" = 2 ] && head -n 1 .agents/installed | grep -q "0\.1\.0" && ! git diff --quiet -- scripts'
do_ 31
want "it is taken back" 'all_files | cmp -s - "$tmp/before"'
sh "$kit/update.sh" . >"$tmp/out" 2>&1
want "and then works as if nothing had been" 'cmp -s "$tmp/out" "$tmp/first"'
exit $bad
