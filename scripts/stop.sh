#!/bin/sh
# Runs when the agent wants to end its turn. Claude Code, Codex, Gemini CLI and Grok Build all call
# this file and all understand its answer: nothing means go, "block" sends the agent back.
limit=${CHECK_LIMIT:-300} # seconds. The hook's own timeout in the agent's config has to be longer
cd "$(dirname "$0")/.." || exit 1
session=$([ -t 0 ] || sed -n 's/.*"session_id" *: *"\([A-Za-z0-9_-]*\)".*/\1/p' | head -n 1)
state=$(git rev-parse --git-path agent-check) && mkdir -p "$state" || exit 1
tries=$state/tries-${session:-none}
say() { # <key> <text>, plus stdin. As JSON, because it is the one form all of them read
  perl -e 'undef $/; my ($k, $t) = @ARGV; my $x = $t . <STDIN>; $x =~ s/[^\x00-\x7f]+/?/g unless utf8::decode(my $y = $x);
    $x =~ s/([\\"])/\\$1/g; $x =~ s/\n/\\n/g; $x =~ s/([\x00-\x1f])/sprintf "\\u%04x", ord $1/ge;
    print $k eq "reason" ? "{\"decision\":\"block\",\"reason\":\"$x\"}\n" : "{\"systemMessage\":\"$x\"}\n"' "$1" "$2"
}

# The default branch, whatever it is called
for main in origin/HEAD origin/main origin/master; do git rev-parse -q --verify "refs/remotes/$main" >/dev/null && break; done

# Nothing to prove: all of it is on the default branch already, or it was green like this before
[ -n "$(git status --porcelain)" ] || ! git merge-base --is-ancestor HEAD "refs/remotes/$main" 2>/dev/null || exit 0
tree() { { git rev-parse HEAD; git diff --binary --no-ext-diff HEAD; git ls-files -o --exclude-standard -z | xargs -0 cksum
  git ls-files -o --exclude-standard -z | xargs -0 perl -e 'printf "%o %s\0", (lstat)[2] // 0, readlink($_) // "" for @ARGV'; } 2>&1 | git hash-object --stdin; }
now=$(tree)
[ "$now" != "$(cat "$state/green" 2>/dev/null)" ] || exit 0

log=$(mktemp) && step=$(mktemp) && used=$(mktemp) || exit 1
trap 'rm -f "$log" "$step" "$used"' EXIT
perl scripts/limit "$limit" sh -c '
  echo scripts/check.sh >"$1"; sh scripts/check.sh || exit $?
  [ ! -f scripts/try.sh ] || { echo scripts/try.sh >"$1"; sh scripts/try.sh >"$2" 2>&1; r=$?; cat "$2"; exit $r; }
' _ "$step" "$used" >"$log" 2>&1 </dev/null
result=$?
[ $result != 124 ] || cat "$used" >>"$log" # it was stopped before it could show this
ran=$(cat "$step" 2>/dev/null); : "${ran:=scripts/check.sh}"
if [ $result = 0 ]; then
  rm -f "$tries"; [ "$(tree)" != "$now" ] || echo "$now" >"$state/green"
  # Not forbidden, but nobody should have to find it in the diff
  gate=$({ git -c core.quotePath=false diff --no-renames --name-only "$main...HEAD"; git -c core.quotePath=false diff --no-renames --name-only HEAD; git -c core.quotePath=false ls-files -o --exclude-standard; } 2>/dev/null |
    grep -E '^(scripts/(check\.sh|try\.sh|stop\.sh|limit|agent|land\.sh|upkeep\.sh)$|(AGENTS\.md|CLAUDE\.md|CODEOWNERS|docs/CODEOWNERS|REVIEW\.md|opencode\.json)$|\.(github|githooks|agents|claude|codex|gemini)/)' | LC_ALL=C sort -u | paste -sd ' ' -)
  {
    [ -z "$gate" ] || echo "The check is green, but this branch changes what decides that: $gate"
    [ ! -s "$used" ] || { echo "scripts/try.sh used it and ended with:"; tail -n 5 "$used" | tail -c 1000; }
  } >"$log"
  [ ! -s "$log" ] || say message '' <"$log"
  exit 0
fi
echo try >>"$tries"
n=$(wc -l <"$tries" | tr -d ' ')
if [ "$n" -gt 3 ]; then
  rm -f "$tries" # it can only be asked again after you wrote something, and then it gets three new tries
  say message "$ran is still red after three tries. This is not done." </dev/null
  exit 0
fi
if [ $result = 124 ]; then why="$ran did not finish in $limit seconds and was stopped. Find out what hangs before you raise the limit."
else why="$ran is red."; fi
hint=''
[ "$n" = 3 ] && hint=' Two fixes failed here. Before trying a third, state the assumption both shared and test whether it is true.'
tail -n 80 "$log" | tail -c 8000 | say reason "$why$hint If the check itself is wrong or something is out of your reach, do not work around it, say what blocks you. Its last output:
"
