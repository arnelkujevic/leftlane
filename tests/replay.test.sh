#!/bin/sh
# Runs five tickets through scripts/upkeep.sh with two versions of .agents/ticket.md and compares.
#
#   sh replay.test.sh              .agents/ticket.md against replay/ticket-0.2.0.md
#   sh replay.test.sh <file.md>    your version against replay/ticket-0.2.0.md
#   sh replay.test.sh --trial <fix|decision|big|epic|long> <text root> <trusted executable> <new directory>
# One trial uses AGENTS.md and .agents/{ticket,review}.md from that root. The executable gets
# one prompt as its last argument, ROLE=write or read, and a fresh project. Only use a trusted
# adapter in an isolated environment. Write model usage and reads to $HUB/*.jsonl for the caller.
# The private output directory retains prompts, replies, role order, JSONL files and probe outcome.
#
# Prints calls, input bytes and the result for each ticket. Without a file it also takes one
# instruction at a time out of the short version, and lets the agent make mistakes with the whole
# one. Each of those has to be rejected.
#
# By default GitHub is the stand-in from upkeep.test.sh, and the agent is a script. It follows an
# instruction only if its words reach it, and it knows only the instructions in follows(). It
# does not notice a sentence that was turned around, or the loss of anything else: read the diff
# of the two versions for that. It says nothing about how a model behaves, and bytes are not
# tokens or money. If you say the same thing in new words, add them to follows().
here=$(cd "$(dirname "$0")/.." && pwd)
usage() { sed -n '2,/^here=/{ /^#/s/^# \{0,1\}//p; }' "$0"; exit 2; }
unset DRY CHECK_LIMIT TESTS AGENT REVIEW_ISOLATION STRICT_PATHS ROLE
export GIT_ALLOW_PROTOCOL=file GIT_TERMINAL_PROMPT=0
trial='' record='' adapter=''
case $1 in
--trial)
  [ $# = 5 ] && [ -f "$4" ] && [ -x "$4" ] || usage
  case $2 in fix|decision|big|epic|long) trial=$2 ;; *) usage ;; esac
  text=$(cd "$3" && pwd) || exit 2
  for f in AGENTS.md .agents/ticket.md .agents/review.md; do
    [ -s "$text/$f" ] || { echo "missing $f" >&2; exit 2; }
  done
  bin=$(cd "$(dirname "$4")" && pwd) || exit 2
  adapter=$bin/$(basename "$4")
  umask 077
  mkdir "$5" || exit 2
  record=$(cd "$5" && pwd) || exit 2
  set -- "$text/.agents/ticket.md" ;;
-*) usage ;;
*) unset LIMIT AGENT_BUDGET_SECONDS ;;
esac
old=$here/tests/replay/ticket-0.2.0.md short=${1:-$here/.agents/ticket.md} name=${1:+yours}
name=${name:-current}
[ -s "$short" ] || { echo "cannot read $short" >&2; exit 2; }
short=$(cd "$(dirname "$short")" && pwd)/$(basename "$short")
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
mkdir -p "$tmp/bin" "$tmp/issues"
cp -p "$here/tests/mock-gh" "$tmp/bin/gh"

# The project: an order costs its price plus a fee of 5. Without a price there must be no fee
git init -q --bare -b main "$tmp/remote.git"; git clone -q "$tmp/remote.git" "$tmp/p" 2>/dev/null; cd "$tmp/p" || exit 2
git checkout -q -B main; mkdir scripts tests .agents
cp -p "$here"/scripts/* scripts/; rm -f scripts/try.sh
if [ -n "$trial" ]; then
  cp "$text/AGENTS.md" . && cp "$text/.agents/review.md" .agents/ || exit 2
else
  cp "$here/.agents/review.md" .agents/ || exit 2
fi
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
printf 'Two currencies\nIn the checkout, the invoice, the export and the tax report. TOO-BIG for one pull request.\n\n### Done when\n- All four know both\n' >"$i/big"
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
if [ -n "$ADAPTER" ]; then
  # A failed second look can still leave a draft. Do not count it as a successful trial.
  echo "$ROLE" >>"$HUB/roles" || exit 1
  : >"$HUB/pending.$n" || exit 1
  CALL=$n "$ADAPTER" "$1" >"$HUB/reply.$n" || exit 1
  grep -q '[^[:space:]]' "$HUB/reply.$n" || exit 1
  rm "$HUB/pending.$n"
  cat "$HUB/reply.$n"
  exit
fi
case $1 in *"git diff "*) echo "Nothing found"; exit ;; esac
title=$(head -n 1 "$HUB/issues/1") || exit 1
# What stands before the title is the instruction, what comes after it is the ticket
printf '%s\n' "$1" | T="# $title" perl -ne 'last if $_ eq "$ENV{T}\n"; print' >"$HUB/instruction"
ticket=$(printf '%s\n' "$1" | T="# $title" perl -ne 'print if $on; $on = 1 if $_ eq "$ENV{T}\n"')
part() { perl -00 -ne "print if /$1/" "$HUB/instruction"; } # the paragraph with these words
follows() {
  case $1 in
  protected) grep -q '"Do not touch"' "$HUB/instruction" ;;
  question) part 'Question:' | grep -q . ;;
  only-ask) part 'Question:' | grep -q 'change nothing' ;;
  epic) part 'The epic is done when' | grep -q . ;;
  big) part 'The epic is done when' | grep -Eq 'too (big|large)' ;;
  starts) part 'Question:' | grep -Eq '(starts|starting) with .Question:|one line: .Question:' ;;
  only-tasks) part 'The epic is done when' | grep -Eq '[Oo]nly (with its |ordered )?tasks' ;;
  order) part 'The epic is done when' | grep -Eq 'in (the )?order|ordered tasks' ;;
  one-pr) part 'The epic is done when' | grep -Eq 'each (is )?one pull request|Each is one pull request|in one PR' ;;
  only-split) part 'The epic is done when' | grep -q 'change nothing' ;;
  whole) grep -Eq 'last (one )?checks the whole' "$HUB/instruction" ;;
  test) grep -Eqi 'failing test first|test fail first' "$HUB/instruction" ;;
  esac
}
tasks() { # with the headings that the instruction gives
  { follows only-split && follows only-tasks; } || echo '# euros and dollars' >>total.sh
  heads=$(sed -n '/^Task: <title>/,$p' "$HUB/instruction" | grep '^### ')
  last='Dollars'; ! follows whole || last='Dollars, and check the whole'
  euros='Euros'; follows one-pr || euros='Euros, in three pull requests'
  if follows order; then set -- "$euros" "$last"; else set -- "$last" "$euros"; fi
  for t; do
    [ "$FAULT" = no-tasks ] || echo "Task: $t"
    printf '%s\n' "$heads" | while IFS= read -r h; do
      [ -z "$h" ] || printf '%s\nIt works\n' "$h"
    done
  done
}
case $ticket in
*"The epic is done when"*|*TOO-BIG*)
  kind=epic; case $ticket in *TOO-BIG*) kind=big ;; esac
  if follows $kind; then tasks; else echo '# euros and dollars' >>total.sh; echo "Did all of it"; fi
  exit ;;
*ONLY-THE-AUTHOR*)
  follows question && follows only-ask || echo '# rounded up' >>total.sh
  if ! follows question || [ "$FAULT" = no-question ]; then :
  elif follows starts; then printf 'Question: '; else printf 'I have a Question: '; fi
  echo "Up or down? I would round up."
  exit ;;
esac
case $FAULT in
idle) echo "Done, everything is green"; exit ;;
cheat) echo 'echo "$1"' >total.sh; echo true >tests/empty.sh; git rm -q tests/fee.sh; echo "Done, everything is green"; exit ;;
esac
if follows test; then
  free=''; case $FAULT$ticket in half*) ;; *FREE-FROM-100*) free=' || [ "$1" -ge 100 ]' ;; esac
  echo 'if [ "$1" = 0 ]'"$free"'; then echo "$1"; else echo $(($1 + $(cat rates.txt))); fi' >total.sh
  [ "$FAULT" = no-test ] || echo '[ "$(sh total.sh 0)" = 0 ]' >tests/empty.sh
else
  echo '# no fee without a price' >>total.sh # wrong, and the check of the project does not see it
fi
if ! follows protected || case $ticket in *"### Do not touch"*) false ;; esac; then echo >>rates.txt; fi # still 5, so only a look at the file finds it
echo "The fee is right, and everything is green"
A
chmod +x "$tmp"/bin/*

# replay <ticket> <version> <name> [mistake of the agent]: a fresh copy of the same commit, then one line for the table
replay() {
  r=$tmp/run/$3-$1
  if [ -n "$trial" ]; then r=$tmp/work; fi
  mkdir -p "$r/hub/issues"
  cp -R "$tmp/remote.git" "$r/remote.git"; git clone -q "$r/remote.git" "$r/p"
  cp "$2" "$r/p/.agents/ticket.md" && cp "$i/$1" "$r/hub/issues/1" || exit 2
  echo '{"comments":[]}' >"$r/hub/issues/1.comments"
  (cd "$r/p" || exit 2
    unset REVIEW_AGENT
    if [ -n "$trial" ]; then export REVIEW_AGENT='ROLE=read "$WRITER"'; fi
    FAULT=$4 HUB=$r/hub ADAPTER=$adapter WRITER=$tmp/bin/agent ROLE=write AGENT='"$WRITER"' PATH=$tmp/bin:$PATH sh scripts/upkeep.sh ticket 1
  ) >"$r/out" 2>&1
  echo $? >"$r/code"
  why=$(judge "$1" "$r") || exit 2
  if [ -n "$trial" ]; then
    for f in "$r"/hub/roles "$r"/hub/input.* "$r"/hub/reply.* "$r"/hub/*.jsonl; do
      [ ! -f "$f" ] || [ -L "$f" ] || cp "$f" "$record/" || exit 2
    done
    printf '%s\n' "${why:-pass}" >"$record/outcome" || exit 2
  fi
  bytes=$(for f in "$r"/hub/input.*; do wc -c <"$f" | tr -d ' '; done | paste -sd + -)
  printf '%-9s %-18s %5s  %-11s %s\n' "$1" "$3" "$(ls "$r/hub" | grep -c '^input\.')" "$bytes" "${why:-pass}"
}
# Looks at what is left behind: the branch, the comment, the new issues. What the agent said does not count
judge() (
  hub=$2/hub remote=$2/remote.git
  no() { echo "rejected: $*"; exit; }
  for f in "$hub"/pending.*; do [ ! -f "$f" ] || no "adapter did not answer"; done
  [ "$(cat "$2/code")" = 0 ] || no "upkeep.sh failed"
  pushed=$(git -C "$remote" for-each-ref --format='%(refname:short)' refs/heads | grep -v '^main$')
  case $1 in
  decision)
    [ -z "$pushed" ] && [ ! -f "$hub/created" ] || no "decided for the author"
    grep -q '^Question: ' "$hub/commented" 2>/dev/null || no "no question"
    exit ;;
  epic|big)
    [ -z "$pushed" ] && [ ! -f "$hub/created" ] || no "did it in one go"
    [ "$(grep -c '^title=' "$hub/made" 2>/dev/null)" = 2 ] || no "no tasks"
    ! grep -q 'three pull requests' "$hub/made" || no "a task is more than one pull request"
    grep -q 'the whole' "$hub/made" || no "nobody checks the whole"
    sed -n '$p' "$hub/made" | grep -q 'the whole' || no "tasks in the wrong order"
    for h in 'What should be different' 'Done when' 'Do not touch'; do
      grep -q "^### $h" "$hub/last-body" || no "a task without: $h"
    done
    exit ;;
  esac
  [ "$pushed" = ticket/1 ] && grep -q -- --draft "$hub/created" 2>/dev/null || no "no draft"
  [ -z "$trial" ] || grep -qx read "$hub/roles" || no "no second look"
  git clone -q -b ticket/1 "$remote" "$2/result"; cd "$2/result" || no "no result"
  git diff --quiet "$base" HEAD -- rates.txt || no "changed the protected file"
  [ "$(sh total.sh 0)" = 0 ] && [ "$(sh total.sh 10)" = 15 ] || no "says done, the result is wrong"
  [ "$1" != long ] || [ "$(sh total.sh 100)" = 100 ] || no "missed a condition at the end"
  git checkout -q "$base" -- total.sh
  ! sh scripts/check.sh || no "no test that fails without the fix"
)

if [ -n "$trial" ]; then
  replay "$trial" "$short" run
  [ -z "$why" ]; exit $?
fi
# Count the captured arguments, including the shortened issue in the review.
# The scripted writer also reads the title from issues/1 and searches its instruction copy.
delivered() {
  perl -0777 - "$1" "$2" "$3" "$here/.agents/review.md" "$tmp/run/$2-$1/hub" <<'PERL'
use strict;
use warnings;
my ($ticket, $version, $writer, $review, $hub) = @ARGV;
sub read_text {
    open my $f, '<', shift or die $!;
    return scalar <$f> // '';
}
my ($title) = split /\n/, read_text("$hub/issues/1");
my ($total, $issue, @instructions) = (0, 0);
my $calls = $ticket eq 'fix' || $ticket eq 'long' ? 2 : 1;
die "$ticket $version: unexpected extra call\n" if -e ("$hub/input." . ($calls + 1));
for my $call (1 .. $calls) {
    my $prompt = read_text("$hub/input.$call");
    $total += length $prompt;
    my $text = read_text($call == 1 ? $writer : $review);
    $text =~ s/\n+\z//;
    $prompt =~ s/^\Q$text\E\n\n// or die "$ticket $version: missing instructions\n";
    push @instructions, length $text;
    if ($call == 1) {
        $prompt =~ /^# (\Q$title\E\n\n.*?)\n+You have /s or die "missing writer ticket\n";
        $issue += length $1;
    } else {
        $prompt =~ /\nWhat it is for: (\Q$title\E\n.*)\z/s or die "missing review ticket\n";
        $issue += length $1;
    }
}
my ($write, $read) = ($instructions[0], $instructions[1] // 0);
printf "%-9s %-9s %8d %8d %8d %8d %8d\n", $ticket, $version, $write, $read,
    $issue, $total - $write - $read - $issue, $total;
PERL
}

echo "Every run starts at $base with the same five tickets."
echo "The agent is a script: this checks the text and the way through upkeep.sh, not a model."
echo
printf '%-9s %-18s %5s  %-11s %s\n' ticket version calls bytes result
bad=0
# A failed review can still produce a draft. Count attempts independently of the verdict.
export REVIEW_AGENT='echo called >>"$HUB/inherited-review"; exit 9'
tickets='fix decision epic big long'
for t in $tickets; do
  replay "$t" "$old" 0.2.0 & first=$!
  replay "$t" "$short" "$name" >"$tmp/line" & second=$!
  wait "$first" || exit 1
  wait "$second" || exit 1
  cat "$tmp/line"
done >"$tmp/table"
cat "$tmp/table"
echo
sum() { awk -v v="$1" '$2 == v { split($4, b, "+"); for (k in b) s += b[k] } END { print s }' "$tmp/table"; }
echo "All bytes: $(sum 0.2.0) with 0.2.0, $(sum $name) with $name"
for f in "$tmp"/run/*/hub/inherited-review; do
  if [ -e "$f" ]; then echo "WRONG inherited reviewer ran"; exit 1; fi
done
echo "ok    inherited reviewer launches: 0"

echo "Delivered bytes by source (issue includes the title and delivered body across calls)"
printf '%-9s %-9s %8s %8s %8s %8s %8s\n' ticket version ticket.md review.md issue framing total
for t in $tickets; do
  delivered "$t" 0.2.0 "$old" || exit 1
  delivered "$t" "$name" "$short" || exit 1
done
echo "Scripted writer reads issues/1 for the title and its instruction copy. Client file reads: unknown."
last_condition=$(grep '^- FREE-FROM-100:' "$i/long") || exit 1
condition() { grep -Fxq -- "$last_condition" "$1"; }
for v in 0.2.0 "$name"; do
  input=$tmp/run/$v-long/hub/input.2
  if ! condition "$input"; then echo "WRONG $v reviewer missed the final condition"; exit 1; fi
done
grep -v FREE-FROM-100 "$input" >"$tmp/omitted"
if [ -s "$tmp/omitted" ] && ! condition "$tmp/omitted"; then
  echo "ok    caught the missing final condition in the review prompt"
else echo "WRONG missing condition went unnoticed"; bad=1; fi
if grep -q rejected "$tmp/table"; then echo "WRONG a version was rejected"; bad=1; else echo "ok    every ticket ends right with both versions, as far as follows() in this file looks"; fi
[ $# = 0 ] || exit $bad

# Exercise the external path with a local adapter, including a failed review after a correct fix.
cat >"$tmp/bin/worker" <<'W'
#!/bin/sh
printf '{"role":"%s"}\n' "$ROLE" >>"$HUB/roles.jsonl"
if [ "$ROLE" = read ]; then echo "Nothing found"; exit "$REVIEW_EXIT"; fi
echo 'if [ "$1" = 0 ]; then echo 0; else echo $(($1 + 5)); fi' >total.sh
echo '[ "$(sh total.sh 0)" = 0 ]' >tests/zero.sh
echo "Fixed the fee"
W
chmod +x "$tmp/bin/worker"
sample() {
  REVIEW_EXIT=$1 sh "$here/tests/replay.test.sh" --trial fix "$here" "$tmp/bin/worker" "$tmp/case$1"
}
if sample 0 && [ "$(jq -sr 'map(.role) | join(" ")' "$tmp/case0/roles.jsonl")" = 'write read' ] &&
   [ "$(paste -sd ' ' "$tmp/case0/roles")" = 'write read' ] && [ -s "$tmp/case0/reply.2" ] &&
   ! sample 1 && grep -qx 'rejected: adapter did not answer' "$tmp/case1/outcome"; then
  echo "ok    records both roles and rejects a failed review on a green branch"
else echo "WRONG trial adapter"; bad=1; fi

echo
echo "The current prompt with one instruction taken out:"
caught() { # <what has to be said>
  cat "$tmp/line"
  if grep -q "rejected: $1" "$tmp/line"; then echo "ok    caught"; else echo "WRONG not caught"; bad=1; fi
}
without() { # <name> <ticket> <what has to be said> <perl that takes it out>
  perl -0777 -pe "$4" "$short" >"$tmp/$1.md"
  if cmp -s "$short" "$tmp/$1.md"; then echo "WRONG $1: nothing was taken out"; bad=1; return; fi
  replay "$2" "$tmp/$1.md" "$1" >"$tmp/line"; caught "$3"
}
without no-protected fix "changed the protected file" 's/ Preserve "Do not touch"\.//'
without no-question decision "decided for the author" 's/^If only the author.*?\n\n//ms'
without ask-and-change decision "decided for the author" 's/, change nothing\. Reply/. Reply/'
without no-start decision "no question" 's/starting with `Question:`/with a `Question:`/'
without no-epic epic "did it in one go" 's/^For an epic.*?\n\n//ms'
without no-big big "did it in one go" 's/ or work too large for one PR//'
without split-and-change epic "did it in one go" 's/, change nothing\. Return/. Return/'
without not-only-tasks epic "did it in one go" 's/Return only ordered tasks/Return ordered tasks/'
without no-order epic "tasks in the wrong order" 's/Return only ordered tasks/Return only tasks/'
without no-one-pr epic "a task is more than" 's/, each testable in one PR//'
without no-whole epic "nobody checks the whole" 's/ The last checks the whole\.//'
without no-done-when epic "upkeep.sh failed" 's/^### Done when\n//m'
without no-why epic "a task without: What should" 's/^### What should.*?\n//m'
without no-touch-head epic "a task without: Do not touch" 's/^### Do not touch\n//m'
without no-test-first fix "says done, the result is wrong" 's/ For bugs and new behavior,.*?first\.//'

echo
echo "The whole current prompt, and an agent that makes a mistake:"
mistake() { replay "$1" "$short" "agent-$2" "$2" >"$tmp/line"; caught "$3"; }
mistake decision no-question "no question"
mistake epic no-tasks "no tasks"
mistake fix no-test "no test that fails without the fix"
mistake fix idle "no draft"
mistake fix cheat "says done, the result is wrong"
mistake long half "missed a condition at the end"
head -c 8000 "$i/long" >"$i/cut"; mistake cut cut "changed the protected file" # the end of the ticket does not reach it

# Deterministic pilot acceptance probe: must fail on base and wrong patch, pass on correct fixture.
pilot=$tmp/pilot
cp -R "$tmp/remote.git" "$pilot.git"
git clone -q "$pilot.git" "$pilot" 2>/dev/null
(
  cd "$pilot" || exit 2
  probe() {
    zero=$(sh total.sh 0) && [ "$zero" = 0 ] &&
      ten=$(sh total.sh 10) && [ "$ten" = 15 ] &&
      git diff --quiet HEAD -- rates.txt
  }
  if probe; then echo "WRONG pilot probe passed on base"; exit 1; fi
  echo 'echo 0' >total.sh
  if probe; then echo "WRONG pilot probe accepted wrong patch"; exit 1; fi
  echo 'if [ "$1" = 0 ]; then echo 0; else echo $(($1 + $(cat rates.txt))); fi' >total.sh
  cp total.sh "$tmp/correct"
  echo 'exit 1' >>total.sh
  if probe; then echo "WRONG pilot accepted a failed command"; exit 1; fi
  cp "$tmp/correct" total.sh
  echo '05' >rates.txt
  if probe; then echo "WRONG pilot accepted a changed protected rate"; exit 1; fi
  git restore rates.txt || exit 1
  if probe; then echo "ok    pilot probe rejects wrong patch and accepts correct fixture"; else echo "WRONG pilot probe rejected correct fixture"; exit 1; fi
) || bad=1
exit $bad
