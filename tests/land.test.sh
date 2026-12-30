#!/bin/sh
# Tests land.sh against a local remote and a gh that only pretends. Needs git.
if [ -n "$1" ]; then export LEFTLANE_CLI=$1; fi
here=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
unset CLAUDECODE CODEX_THREAD_ID GEMINI_CLI OPENCODE METHOD LAND_CLI; export AGENT=none
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
export WAIT=0 GH=$tmp/gh
mkdir -p "$GH" "$tmp/bin"
git init -q --bare -b main "$tmp/remote.git"; export REMOTE=$tmp/remote.git

# gh: one folder per pull request, with the fields land.sh reads
cat >"$tmp/bin/gh" <<'G'
#!/bin/sh
d=$GH/$3
case "$1 $2" in
"repo view") echo main ;;
"api repos/"*check-runs*) [ ! -f "$GH/main-fail" ] || exit 1; cat "$GH/main-check" 2>/dev/null || echo success ;;
"pr view")
  branch=$(cat "$d/branch"); sha=$(git -C "$REMOTE" rev-parse "$branch")
  case "$*" in
  *--json\ number,url,state,*)
    [ ! -f "$d/stale" ] || sha=$(git -C "$REMOTE" rev-parse main)
    st=$(cat "$d/state" 2>/dev/null || echo OPEN)
    dr=$(cat "$d/draft" 2>/dev/null || echo false)
    fk=$(cat "$d/fork" 2>/dev/null || echo false)
    rv=$(cat "$d/review" 2>/dev/null || echo "")
    bs=$(cat "$d/base" 2>/dev/null || echo main)
    cc=SUCCESS; [ ! -f "$d/red" ] || cc=FAILURE
    printf '{"number":%s,"url":"https://github.com/o/r/pull/%s","state":"%s","isDraft":%s,"isCrossRepository":%s,"reviewDecision":"%s","baseRefName":"%s","headRefName":"%s","headRefOid":"%s","statusCheckRollup":[{"name":"check","status":"COMPLETED","conclusion":"%s"}]}\n' "$3" "$3" "$st" "$dr" "$fk" "$rv" "$bs" "$branch" "$sha" "$cc" ;;
  *statusCheckRollup*) [ -f "$d/nochecks" ] && echo 0 || echo 1 ;;
  *) printf '%s\n' "$(cat "$d/state" 2>/dev/null || echo OPEN)" "$(cat "$d/draft" 2>/dev/null || echo false)" "$(cat "$d/fork" 2>/dev/null || echo false)" "$(cat "$d/review" 2>/dev/null || echo NONE)" "$(cat "$d/base" 2>/dev/null || echo main)" "$branch" "$sha" ;;
  esac ;;
"pr checks")
  [ ! -f "$d/moves" ] || git -C "$REMOTE" update-ref refs/heads/main "$(git -C "$REMOTE" commit-tree -p main -m moved 'main^{tree}')"
  [ ! -f "$d/slow" ] || sleep 1000
  [ ! -f "$d/red" ] ;;
"pr merge")
  sha=$(git -C "$REMOTE" rev-parse "$(cat "$d/branch")")
  [ "$6" = "$sha" ] || exit 1
  git -C "$REMOTE" update-ref refs/heads/main "$sha"; echo "$4" >"$d/merged" ;;
*) exit 1 ;;
esac
G
chmod +x "$tmp/bin/gh"; PATH=$tmp/bin:$PATH

git clone -q "$REMOTE" "$tmp/p" 2>/dev/null; cd "$tmp/p" || exit 2
git checkout -q -B main; mkdir scripts
# Red as soon as a and b are both there: each is fine alone, together they are not
printf '[ ! -f hang ] || sleep 1000\ntest -f base && ! { [ -f a ] && [ -f b ]; }\n' >scripts/check.sh
echo 1 >base; mkdir tests; echo 1 >tests/one.sh; echo 2 >tests/two.sh; git add .; git commit -qm base; git push -q origin main 2>/dev/null
pr() { # <number> <file> <text>
  git checkout -q -b "b$1" "${4:-main}"; mkdir -p "$(dirname "$2")"; echo "$3" >"$2"; git add .; git commit -qm "$1"; git push -q origin "b$1" 2>/dev/null
  mkdir "$GH/$1"; echo "b$1" >"$GH/$1/branch"; git checkout -q main
}
pr 1 a 1;  pr 2 b 1;  pr 3 base 2;  pr 4 base 3;  pr 5 c 1
pr 6 d 1;  echo true >"$GH/6/draft"
pr 7 e 1;  echo true >"$GH/7/fork"
pr 8 f 1;  touch "$GH/8/red"
pr 9 g 1;  touch "$GH/9/nochecks"
pr 10 scripts/check.sh true
pr 24 AGENTS.md "new rule"
pr 25 docs/CODEOWNERS "* @other"
pr 27 REVIEW.md "review rules"
pr 34 scripts/policy.json "{}"
pr 35 scripts/render-policy.sh "exit 0"
pr 11 h 1; touch "$GH/11/moves"
pr 12 i 1; echo CHANGES_REQUESTED >"$GH/12/review"
pr 13 j 1; echo b1 >"$GH/13/base"
echo mine >base   # uncommitted work of the user, must survive

bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "FAIL  $1"; bad=1; fi; }
merged() { [ -f "$GH/$1/merged" ]; }
out=$(sh "$here/scripts/land.sh" 1 2 3 4 5 6 7 8 9 10 11 12 13 2>&1); code=$?
echo "$out" | sed 's/^/      /'
has() { echo "$out" | grep -q "$1"; }
want "a good one is merged" "merged 1"
want "green alone, red together with main: left" "! merged 2 && has '#2: scripts/check.sh is red'"
want "the next one still gets its turn" "merged 3 && merged 5"
want "a conflict is left, with the file" "! merged 4 && has '#4: conflicts with main in base'"
want "draft is left" "! merged 6"
want "fork is left" "! merged 7"
want "red on GitHub is left" "! merged 8 && has '#8: a check on GitHub is red'"
want "no check on GitHub is left" "! merged 9 && has '#9: no check started'"
want "a changed check is left" "! merged 10 && has '#10: changes what decides'"
want "main moved while waiting: left" "! merged 11 && has '#11: main moved'"
want "requested changes: left" "! merged 12"
want "another base is left" "! merged 13"
want "exit code says that some are left" "[ $code = 1 ] && has '3 merged, 10 left'"
want "nothing of a red one was pushed" "[ \"\$(git -C '$REMOTE' rev-parse b2)\" = \"\$(git rev-parse b2)\" ]"
want "your checkout is untouched" "[ \"\$(cat base)\" = mine ] && [ \"\$(git branch --show-current)\" = main ]"
want "no worktree is left behind" "[ \"\$(git worktree list | wc -l)\" -eq 1 ]"
want "an agent cannot start it" "! CLAUDECODE=1 sh '$here/scripts/land.sh' 5 >/dev/null 2>&1"
want "nor can opencode" "OPENCODE=1 sh '$here/scripts/land.sh' 5 2>&1 | grep -q 'a person starts it'"
git checkout -q -- base; pr 14 k 1
want "exit 0 when all are merged" "METHOD=squash sh '$here/scripts/land.sh' 14 >/dev/null 2>&1 && [ \"\$(cat '$GH/14/merged')\" = --squash ]"
pr 15 tests/one.sh 2; git checkout -q b15; git mv tests/two.sh tests/three.sh; git commit -qm "Moves a test"; git push -q origin b15 2>/dev/null; git checkout -q main
pr 16 l 2; git checkout -q b16; git rm -q tests/two.sh; git commit -qm "Deletes a test"; git push -q origin b16 2>/dev/null; git checkout -q main
out=$(sh "$here/scripts/land.sh" 16 15 2>&1)
want "a deleted test is left" "! merged 16 && has '#16: takes tests away.*tests/two.sh'"
want "changed tests are merged, but named" "merged 15 && has '#15, changed existing tests.*tests/one.sh tests/three.sh'"
git fetch -q origin; git reset -q --hard origin/main
pr 29 tests/one.sh ' '
pr 30 p 1; git checkout -q b30; git mv tests/three.sh tests/three.sh.tmp; git commit -qm "Switches a test off"; git push -q origin b30 2>/dev/null; git checkout -q main
pr 31 tests/four.js 1; sh "$here/scripts/land.sh" 31 >/dev/null 2>&1; git fetch -q origin; git reset -q --hard origin/main
pr 32 q other; git checkout -q b32; git mv tests/four.js tests/four.ts; git commit -qm "To TypeScript"; git push -q origin b32 2>/dev/null; git checkout -q main
pr 33 r 1; git checkout -q b33; rm tests/three.sh; ln -s /dev/null tests/three.sh; git add .; git commit -qm "Links a test to nothing"; git push -q origin b33 2>/dev/null; git checkout -q main
out=$(sh "$here/scripts/land.sh" 29 30 33 32 2>&1)
want "a test in another language is merged" "merged 32"
want "a test that became a link is left" "! merged 33 && has '#33: takes tests away.*tests/three.sh'"
want "an emptied test is left" "! merged 29 && has '#29: takes tests away.*tests/one.sh'"
want "a test with another ending is left" "! merged 30 && has '#30: takes tests away.*tests/three.sh'"
out=$(sh "$here/scripts/land.sh" 24 25 27 34 35 2>&1)
want "a changed AGENTS.md is left" "! merged 24 && has '#24: changes what decides.*AGENTS.md'"
want "a changed CODEOWNERS is left" "! merged 25 && has '#25: changes what decides.*docs/CODEOWNERS'"
want "a changed REVIEW.md is left" "! merged 27 && has '#27: changes what decides.*REVIEW.md'"
want "the policy source is left" "! merged 34 && has '#34: changes what decides.*scripts/policy.json'"
want "the policy renderer is left" "! merged 35 && has '#35: changes what decides.*scripts/render-policy.sh'"
pr 17 hang 1; pr 18 m 1; touch "$GH/18/slow"; pr 19 n 1
out=$(LIMIT=2 CHECKS=2 sh "$here/scripts/land.sh" 17 18 19 2>&1)
want "a check that hangs is ended and left" "! merged 17 && has '#17: scripts/check.sh did not finish'"
want "GitHub checks that never end are left" "! merged 18 && has '#18: the checks on GitHub did not finish'"
want "the one after them still gets its turn" "merged 19"

# Conflicts, with an agent that only pretends. It gets the prompt as its last argument
cat >"$tmp/solver" <<'A'
#!/bin/sh
echo "$1" >"$GH/prompt"
case $SOLVER in
good) printf 'both\n' >base ;;
lazy) echo "They contradict each other." ;;
eager) printf 'both\n' >base; echo x >extra ;;
wrong) rm base ;;
esac
A
chmod +x "$tmp/solver"
conflict() { # <number> <what the agent does>
  git checkout -q main; git fetch -q origin; git reset -q --hard origin/main
  pr "$1" base "from $1"; echo "main before $1" >base; git commit -qam "main before $1"; git push -q origin main 2>/dev/null
  out=$(AGENT="$tmp/solver" SOLVER=$2 sh "$here/scripts/land.sh" "$1" 2>&1)
}
conflict 20 good
want "a conflict the agent solved is merged, and named" "merged 20 && has '#20, the agent solved a conflict.*base' && [ \"\$(git -C '$REMOTE' show main:base)\" = both ]"
want "the agent hears which file" "grep -q 'conflict markers in: base' '$GH/prompt'"
conflict 21 lazy
want "one it cannot solve is left, with its reason" "! merged 21 && has '#21: conflicts.*contradict'"
conflict 22 eager
want "an agent that changes more is stopped" "! merged 22 && has '#22: .*more than that: extra'"
conflict 23 wrong
want "a wrong answer is caught by the check" "! merged 23 && has '#23: scripts/check.sh is red'"
git checkout -q main; git fetch -q origin; git reset -q --hard origin/main
echo "initial" >"café.md"; git add "café.md"; git commit -qm "add café"; git push -q origin main 2>/dev/null
pr 26 "café.md" "from 26"; echo "main before 26" >"café.md"; git commit -qam "main before 26"; git push -q origin main 2>/dev/null
out=$(AGENT="$tmp/solver" SOLVER=lazy sh "$here/scripts/land.sh" 26 2>&1)
want "an unsolved conflict in a non-ASCII file is left" "! merged 26 && has '#26: conflicts.*contradict'"
pr 28 o 1; echo failure >"$GH/main-check"
out=$(sh "$here/scripts/land.sh" 28 2>&1); code=$?
want "red default branch: stops before merging" "[ \$code = 1 ] && has 'main is red on GitHub' && ! merged 28"
echo startup_failure >"$GH/main-check"; out=$(sh "$here/scripts/land.sh" 28 2>&1); code=$?
want "a check on main that could not start: stops too" "[ \$code = 1 ] && has 'main is red on GitHub' && ! merged 28"
rm -f "$GH/main-check"; touch "$GH/main-fail"; out=$(sh "$here/scripts/land.sh" 28 2>&1); code=$?
want "GitHub does not say how main is: stops too" "[ \$code = 1 ] && has 'cannot read' && ! merged 28"
rm -f "$GH/main-fail"
echo cancelled >"$GH/main-check"; out=$(sh "$here/scripts/land.sh" 28 2>&1); code=$?; rm "$GH/main-check"
want "a cancelled check on main is not red: merges" "[ \$code = 0 ] && merged 28"
cli=${LEFTLANE_CLI:-}
if [ -z "$cli" ] && command -v go >/dev/null && [ -f "$here/go.mod" ]; then
  (cd "$here" && GOPROXY=off go build -trimpath -o "$tmp/cli" ./cmd/leftlane) || exit 1
  cli=$tmp/cli
fi
if [ -n "$cli" ]; then
  git fetch -q origin; git reset -q --hard origin/main
  pr 36 approved.txt yes
  for tool in go perl jq; do
    printf '#!/bin/sh\necho %s >>"$GH/hits"\nexit 99\n' "$tool" >"$tmp/bin/$tool"
    chmod +x "$tmp/bin/$tool"
  done
  export LEFTLANE_CLI="$cli" REQUIRE_APPROVAL=1
  out=$(sh "$here/scripts/land.sh" 36 2>&1)
  want "missing approval leaves the branch for retry" "! merged 36 && has 'final check refused merge'"
  echo APPROVED >"$GH/36/review"; touch "$GH/36/stale"
  out=$(sh "$here/scripts/land.sh" 36 2>&1)
  want "a stale final SHA refuses the merge" "! merged 36 && has 'final check refused merge'"
  rm "$GH/36/stale"
  out=$(sh "$here/scripts/land.sh" 36 2>&1)
  want "approved retry merges with the CLI and no Perl" 'merged 36 && [ ! -e "$GH/hits" ]'

  cat >"$tmp/resolver" <<'R'
#!/bin/sh
[ "$1" = dist ] || exit 2
echo "$CLI_PATH"
R
  chmod +x "$tmp/resolver"
  mkdir "$tmp/store"; : >"$tmp/pin"
  pr 37 pinned.txt yes; echo APPROVED >"$GH/37/review"
  printf '%s\n' "$tmp/resolver" "$tmp/store" 0.3.0 "$tmp/pin" >.git/agent-cli
  export CLI_PATH="$cli"; unset LEFTLANE_CLI LAND_CLI
  out=$(sh "$here/scripts/land.sh" 37 2>&1)
  want "pinned project lands with no Go, Perl or jq" 'merged 37 && [ ! -e "$GH/hits" ]'
fi
out=$(LEFTLANE_CLI="$tmp/missing-cli" sh "$here/scripts/land.sh" 38 2>&1); code=$?
want "missing CLI stops before landing with a clear error" '[ "$code" = 2 ] && has "leftlane CLI is missing or not executable"'
exit $bad
