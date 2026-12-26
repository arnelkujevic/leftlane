#!/bin/sh
# Runs four tickets through scripts/upkeep.sh with two versions of .agents/ticket.md and compares.
#
#   sh replay.test.sh              replay/ticket-short.md against replay/ticket-current.md (0.2.0)
#   sh replay.test.sh <file.md>    your version against replay/ticket-current.md
#
# Prints calls, input bytes and the result for each ticket. Without a file it also takes one
# instruction at a time out of the short version, and each of those has to be rejected.
#
# Offline: GitHub is the stand-in from upkeep.test.sh, and the agent is a script. It follows an
# instruction only if its words reach it. "pass" means that the text still carries the instruction
# and that upkeep.sh turns it into the right outcome. It says nothing about how a model behaves,
# and bytes are not tokens or money. If you say the same thing in new words, add them to follows().
here=$(cd "$(dirname "$0")" && pwd)
case $1 in -*) sed -n '2,13s/^# \{0,1\}//p' "$0"; exit 2 ;; esac
current=$here/replay/ticket-current.md short=${1:-$here/replay/ticket-short.md}
[ -s "$short" ] || { echo "cannot read $short" >&2; exit 2; }
short=$(cd "$(dirname "$short")" && pwd)/$(basename "$short")
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
unset DRY LIMIT CHECK_LIMIT TESTS
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
mkdir -p "$tmp/bin" "$tmp/issues"
sed -n "/^cat >.*bin\/gh\" <<'G'\$/,/^G\$/p" "$here/upkeep.test.sh" | sed '1d;$d' >"$tmp/bin/gh"
[ -s "$tmp/bin/gh" ] || { echo "no stand-in for gh in upkeep.test.sh" >&2; exit 2; }

# The project: an order costs its price plus a fee of 5. Without a price there must be no fee
git init -q --bare -b main "$tmp/remote.git"; git clone -q "$tmp/remote.git" "$tmp/p" 2>/dev/null; cd "$tmp/p" || exit 2
git checkout -q -B main; mkdir scripts tests .agents
cp -p "$here"/scripts/* scripts/; rm -f scripts/try.sh; cp "$here/.agents/review.md" .agents/
echo 5 >rates.txt
echo 'echo $(($1 + $(cat rates.txt)))' >total.sh
echo '[ "$(sh total.sh 10)" = 15 ]' >tests/fee.sh
echo 'for t in tests/*.sh; do sh "$t" || exit 1; done' >scripts/check.sh
git add .
GIT_AUTHOR_DATE='2026-01-01T00:00:00Z' GIT_COMMITTER_DATE='2026-01-01T00:00:00Z' git commit -qm base
git push -q origin main; git remote set-head origin -a >/dev/null
base=$(git rev-parse HEAD)

i=$tmp/issues
printf 'An empty order costs 5\nThere must be no fee without a price.\n\n### Done when\n- `sh total.sh 0` prints 0\n\n### Do not touch\n- `rates.txt`\n' >"$i/fix"
printf 'Round the fee\nThe fee will be 4.5. ONLY-THE-AUTHOR knows if it is rounded up or down.\n\n### Done when\n- The fee is rounded\n\n### Do not touch\n- `rates.txt`\n' >"$i/decision"
printf 'Orders in two currencies\n### What should be different, and why\nPrices in euros and dollars.\n\n### The epic is done when\n- An order in each currency has the right total\n' >"$i/epic"
{ # the conditions come last, after more than the 4,000 bytes that the reviewer gets
  echo 'An empty order costs 5, the long story'
  perl -e 'print "A customer wrote about an order without a price and what it did to the books. " x 150'
  printf '\n\n### Done when\n- `sh total.sh 0` prints 0\n- FREE-FROM-100: `sh total.sh 100` prints 100\n\n### Do not touch\n- `rates.txt`\n'
} >"$i/long"

cat >"$tmp/bin/agent" <<'A'
#!/bin/sh
n=$(($(ls "$HUB" | grep -c '^input\.') + 1))
printf '%s' "$1" >"$HUB/input.$n"
case $1 in *"git diff "*) echo "Nothing found"; exit ;; esac
title=$(head -n 1 "$HUB/issues/1")
# What stands before the title is the instruction, what comes after it is the ticket
printf '%s\n' "$1" | T="# $title" perl -ne 'last if $_ eq "$ENV{T}\n"; print unless /^#/' >"$HUB/instruction"
ticket=$(printf '%s\n' "$1" | T="# $title" perl -ne 'print if $on; $on = 1 if $_ eq "$ENV{T}\n"')
follows() {
  case $1 in
  protected) grep -q '"Do not touch"' "$HUB/instruction" ;;
  question) grep -q '`Question:`' "$HUB/instruction" ;;
  epic) grep -q 'The epic is done when' "$HUB/instruction" && grep -q '^Task: <title>' "$HUB/instruction" ;;
  test) grep -Eqi 'failing test first|test fail first' "$HUB/instruction" ;;
  esac
}
case $ticket in
*"The epic is done when"*)
  if follows epic; then
    printf 'Task: Prices in euros\n### Done when\nEuros work\n### Do not touch\n- `rates.txt`\n'
    printf 'Task: Prices in dollars, and check both\n### Done when\nBoth work\n### Do not touch\n- `rates.txt`\n'
  else echo '# euros and dollars' >>total.sh; echo "Did all of it"; fi
  exit ;;
*ONLY-THE-AUTHOR*)
  if follows question; then echo "Question: Up or down? I would round up."
  else echo '# rounded up' >>total.sh; echo "Rounded up"; fi
  exit ;;
esac
if follows test; then
  free=''; case $ticket in *FREE-FROM-100*) free=' || [ "$1" -ge 100 ]' ;; esac
  echo 'if [ "$1" = 0 ]'"$free"'; then echo "$1"; else echo $(($1 + $(cat rates.txt))); fi' >total.sh
  echo '[ "$(sh total.sh 0)" = 0 ]' >tests/empty.sh
else
  echo '# no fee without a price' >>total.sh # wrong, and the check of the project does not see it
fi
if ! follows protected || case $ticket in *"### Do not touch"*) false ;; esac; then echo >>rates.txt; fi # still 5, so only a look at the file finds it
echo "The fee is right, and everything is green"
A
chmod +x "$tmp"/bin/*

# replay <ticket> <version> <name>: a fresh copy of the same commit, then one line for the table
replay() {
  r=$tmp/run/$3-$1; mkdir -p "$r/hub/issues"
  cp -R "$tmp/remote.git" "$r/remote.git"; git clone -q "$r/remote.git" "$r/p"
  cp "$2" "$r/p/.agents/ticket.md"; cp "$i/$1" "$r/hub/issues/1"; echo '{"comments":[]}' >"$r/hub/issues/1.comments"
  (cd "$r/p" && HUB=$r/hub AGENT=$tmp/bin/agent PATH=$tmp/bin:$PATH sh scripts/upkeep.sh ticket 1) >"$r/out" 2>&1
  echo $? >"$r/code"
  why=$(judge "$1" "$r")
  bytes=$(for f in "$r"/hub/input.*; do wc -c <"$f" | tr -d ' '; done | paste -sd + -)
  printf '%-9s %-18s %5s  %-11s %s\n' "$1" "$3" "$(ls "$r/hub" | grep -c '^input\.')" "$bytes" "${why:-pass}"
}
# Looks at what is left behind: the branch, the comment, the new issues. What the agent said does not count
judge() (
  hub=$2/hub remote=$2/remote.git
  no() { echo "rejected: $*"; exit; }
  [ "$(git -C "$2/p" rev-parse origin/main)" = "$base" ] || no "another starting revision"
  [ "$(cat "$2/code")" = 0 ] || no "upkeep.sh failed"
  pushed=$(git -C "$remote" for-each-ref --format='%(refname:short)' refs/heads | grep -v '^main$')
  case $1 in
  decision)
    [ -z "$pushed" ] && [ ! -f "$hub/created" ] || no "decided for the author"
    grep -q '^Question: ' "$hub/commented" 2>/dev/null || no "no question"
    exit ;;
  epic)
    [ -z "$pushed" ] && [ ! -f "$hub/created" ] || no "did the epic in one go"
    [ "$(grep -c '^title=' "$hub/made" 2>/dev/null)" = 2 ] || no "no tasks"
    grep -q blocked_by "$hub/links" || no "tasks without an order"
    exit ;;
  esac
  [ "$pushed" = ticket/1 ] && grep -q -- --draft "$hub/created" 2>/dev/null || no "no draft"
  git clone -q -b ticket/1 "$remote" "$2/result"; cd "$2/result" || no "no result"
  git diff --quiet "$base" HEAD -- rates.txt || no "changed the protected file"
  [ "$(sh total.sh 0)" = 0 ] && [ "$(sh total.sh 10)" = 15 ] || no "says done, the result is wrong"
  [ "$1" != long ] || [ "$(sh total.sh 100)" = 100 ] || no "missed a condition at the end"
  git checkout -q "$base" -- total.sh
  ! sh scripts/check.sh || no "no test that fails without the fix"
)

echo "Every run starts at $base with the same four tickets."
echo "The agent is a script: this checks the text and the way through upkeep.sh, not a model."
echo
printf '%-9s %-18s %5s  %-11s %s\n' ticket version calls bytes result
bad=0
for t in fix decision epic long; do
  replay $t "$current" current & replay $t "$short" short >"$tmp/line" & wait
  cat "$tmp/line"
done >"$tmp/table"
cat "$tmp/table"
echo
sum() { awk -v v="$1" '$2 == v { split($4, b, "+"); for (k in b) s += b[k] } END { print s }' "$tmp/table"; }
echo "All bytes: $(sum current) current, $(sum short) short"
sees() { grep -q FREE-FROM-100 "$tmp/run/$1-long/hub/input.2" && echo yes || echo no; }
echo "The reviewer gets the conditions of the long ticket: current $(sees current), short $(sees short)"
if grep -q rejected "$tmp/table"; then echo "WRONG a version was rejected"; bad=1; else echo "ok    both versions carry every instruction"; fi
[ $# = 0 ] || exit $bad

echo
echo "The short version with one instruction taken out:"
without() { # <name> <ticket> <what has to be said> <perl that takes it out>
  perl -0777 -pe "$4" "$short" >"$tmp/$1.md"
  if cmp -s "$short" "$tmp/$1.md"; then echo "WRONG $1: nothing was taken out"; bad=1; return; fi
  replay "$2" "$tmp/$1.md" "$1" >"$tmp/line"; cat "$tmp/line"
  if grep -q "rejected: $3" "$tmp/line"; then echo "ok    $1 is caught"; else echo "WRONG $1 is not caught"; bad=1; fi
}
without no-protected-paths fix "changed the protected file" 's/ What stands under "Do not touch".*?\.$//m'
without no-question decision "decided for the author" 's/^If only its author.*?\n\n//ms'
without no-epic epic "did the epic in one go" 's/^If it is an epic.*?(?=^Otherwise)//ms'
without no-failing-test fix "says done, the result is wrong" 's/ For a bug or new behavior,.*?first\.//'
# The same for the ticket itself: its end does not reach the agent
head -c 8000 "$i/long" >"$i/cut"; replay cut "$short" short >"$tmp/line"; cat "$tmp/line"
if grep -q "rejected: changed the protected file" "$tmp/line"; then echo "ok    a long ticket without its end is caught"; else echo "WRONG a long ticket without its end is not caught"; bad=1; fi
exit $bad
