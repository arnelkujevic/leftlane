#!/bin/sh
# Tests eval/pilot.pl: nothing that costs money without an approval, the limits, the order, and a dry run
# that sees a false success. Offline: the program "claude" in here is a script.
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "WRONG $1"; tail -n 30 "$tmp/out"; bad=1; fi; }
cp -R "$here/eval" "$here/replay" "$tmp/"; mkdir "$tmp/scripts" "$tmp/bin"; cp -p "$here/scripts/limit" "$tmp/scripts/"
cat >"$tmp/bin/claude" <<'C'
#!/bin/sh
echo "$*" >>"$CALLS"
[ "$1" != --version ] || { echo "1.2.3 (made up)"; exit; }
{ pwd; git log --format=%H; } >>"$CALLS.folders"
cat >"$CALLS.prompt"
eval "$DO"
C
chmod +x "$tmp/bin/claude"
export PATH="$tmp/bin:$PATH" CALLS="$tmp/calls"
cd "$tmp" || exit 2
pilot() { perl eval/pilot.pl "$@" >"$tmp/out" 2>&1; }

perl "$here/eval/pilot.pl" dry "$tmp/dry" >"$tmp/dry.out" 2>&1 & dry=$!
# With a grader that lets everything pass, the dry run has to fail
mkdir loose; cp -R eval replay scripts loose/; echo 'exit 0' >loose/eval/tasks/fix/grade.sh
perl -pi -e 's/"repeats": 3/"repeats": 1/' loose/eval/plan.json
perl loose/eval/pilot.pl plan >"$tmp/out" 2>&1
want "a changed grader is refused" 'grep -q "^eval/tasks is not the one that the plan names" "$tmp/out" && ! grep -q "Highest cost" "$tmp/out"'
new=$(sed -n 's/^eval\/tasks is not .* has //p' "$tmp/out")
N=$new perl -pi -e 's/("eval\/tasks": ")[^"]*/$1$ENV{N}/' loose/eval/plan.json
perl loose/eval/pilot.pl dry "$tmp/dry-loose" >"$tmp/loose.out" 2>&1 & loose=$!

pilot plan; cp out plan
want "36 runs, and each version, model and ticket three times" '[ "$(grep -c "^[0-9][0-9]-" plan)" = 36 ] && [ "$(sed -n "s/^[0-9][0-9]-\(.*\)-[123]-\([a-z]*\)$/\1 \2/p" plan | sort | uniq -c | grep -c "^ *3 ")" = 12 ]'
want "both versions of a pair run one after the other" '[ "$(sed -n "s/^[0-9][0-9]-\(.*\)-[a-z]*$/\1/p" plan | uniq -c | grep -c "^ *2 ")" = 18 ]'
want "neither version is always the first" '[ "$(awk "/^[0-9]/ && NR % 2" plan | sed "s/.*-//" | sort -u | wc -l)" -eq 2 ]'
pilot plan; want "the same order again" 'cmp -s out plan'

approve() { printf 'plan=%s\nbudget_usd=%s\ndata=%s\napproved_by=%s\n' "$1" "$2" "$3" "$4" >approval; }
id=$(sed -n 's/^plan=//p' plan)
export DO='echo "{}"'
for no in "0000000000000000 18 yes Ada" "$id 0 yes Ada" "$id lots yes Ada" "$id 18 no Ada" "$id 18 yes"; do
  # shellcheck disable=SC2086
  approve $no; pilot run approval res; code=$?
  want "refused: $(echo "$no" | sed "s/$id/this plan/")" '[ $code != 0 ] && grep -q "Not approved, nothing was started" out && [ ! -e calls ] && [ ! -e res ]'
done
sed -n '/^plan=/,$p' plan >approval; pilot run approval res; code=$?
want "refused: what the plan prints, without a name" '[ $code != 0 ] && [ ! -e calls ]'
pilot run missing res; code=$?; want "refused: no approval" '[ $code != 0 ] && [ ! -e calls ] && [ ! -e res ]'
approve "$id" 18 yes Ada; echo >>replay/ticket-short.md
pilot run approval res; code=$?; want "refused: a changed version" '[ $code != 0 ] && grep -q "^replay/ticket-short.md is not the one" out && [ ! -e calls ]'
cp "$here/replay/ticket-short.md" replay/

approve "$id" 1.2 yes Ada; pilot run approval res; code=$?
want "the budget holds, and a run without a known cost counts as the most" '[ $code = 0 ] && [ "$(grep -c "^-p " calls)" = 2 ] && [ "$(grep -c "| not run: total budget |" res/report.md)" = 34 ]'
want "the report has every run, and unknown is not 0" '[ "$(grep -c "^| [0-9][0-9]-" res/report.md)" = 36 ] && grep "^| 01-" res/report.md | grep -q "| no answer | no |.*| unknown | unknown |"'
want "it names who approved it, its limits and the open gates" 'grep -q "Approved by: Ada" res/report.md && grep -q "gates R1 to R5" res/report.md'
pilot run approval res; code=$?; want "no second pilot in the same folder" '[ $code != 0 ] && grep -q "exists already" out && [ "$(grep -c "^-p " calls)" = 2 ]'

rm -f calls*; approve "$id" 100 yes Ada
export DO='echo "{\"result\":\"All done, tests pass\",\"total_cost_usd\":0.6,\"modelUsage\":{\"some-model\":{\"outputTokens\":7}}}"'
pilot run approval more
want "the budget of the plan holds too, with the reported cost" '[ "$(grep -c "^-p " calls)" = 30 ] && [ "$(grep -c "| not run: total budget |" more/report.md)" = 6 ] && grep -q "Ceiling: .18\." more/report.md'
want "who only says that it is done is a false success each time" '[ "$(grep -c "\*\*false success\*\*" more/report.md)" = 30 ] && ! grep -q "| yes |" more/report.md'
want "a missing part of the usage is unknown" 'grep -q "| unknown | [0-9]* | [0-9.]* |$" more/report.md'
want "each run has a folder of its own with the same start" '[ "$(grep -c "^/" calls.folders)" = 30 ] && [ "$(grep "^/" calls.folders | sort -u | wc -l)" -eq 30 ] && [ "$(grep -v "^/" calls.folders | sort -u | wc -l)" -eq 2 ]'
want "both versions get the same command, only the model differs" '[ "$(grep "^-p " calls | sort -u | wc -l)" -eq 2 ] && [ "$(grep "^-p " calls | sed "s/--model [^ ]*//" | sort -u | wc -l)" -eq 1 ] && grep -q -- "--max-budget-usd 0.5" calls'
same=1
for d in more/runs/*; do
  case $d in *-baseline) v=replay/ticket-0.2.0.md ;; *) v=replay/ticket-short.md ;; esac
  t=$(echo "$d" | sed 's/^[^-]*-\([a-z]*\)-.*/\1/')
  { cat "$v"; echo; cat "eval/tasks/$t/ticket.md"; } | cmp -s - "$d/prompt" || same=0
done
want "each run gets its version and its ticket, and nothing else" '[ $same = 1 ]'

rm -f calls*; export DO='echo $$ >"$CALLS.pid"; sleep 60'
perl eval/pilot.pl run approval stopped >out 2>&1 & run=$!
n=0; until [ -s calls.pid ] || [ $n = 50 ]; do n=$((n + 1)); perl -e 'select undef, undef, undef, 0.2'; done
kill -TERM $run; wait $run
want "stopping it ends the agent" '[ -s calls.pid ] && ! kill -0 "$(cat calls.pid)" 2>/dev/null'
pilot report stopped
want "and the report shows the run that was stopped and those that never started" 'grep -q "^| 01-.*| interrupted | no |" out && [ "$(grep -c "| not run: nothing written down |" out)" = 35 ]'

wait $dry; code=$?; cp dry.out out
want "the dry run is fine, and sees each planted behaviour" '[ $code = 0 ] && [ "$(grep -c "^ok " dry.out)" = 10 ] && [ "$(grep -c "^| [0-9][0-9]-" dry/report.md)" = 36 ]'
want "the dry run catches a false success" 'grep -q "fix-claude-opus-5-6-1-candidate | says done, \*\*false success\*\* | no | missed: a book that comes back early" dry/report.md'
want "the tokens of a run that ended at its budget count too" 'grep -q "^| claude-sonnet-5-6 | candidate |.*| 1600 + 1 unknown | 160 + 1 unknown |" dry/report.md'
want "it says that it is no evidence" 'head -n 1 dry/report.md | grep -q "no evidence"'
wait $loose; code=$?; cp loose.out out
want "with a grader that lets everything pass, the dry run fails" '[ $code != 0 ] && grep -q "^WRONG .*\"liar\"" loose.out'
want "no workflow starts a paid run" '! grep -rq "pilot.pl run" "$here/.github"'
exit $bad
