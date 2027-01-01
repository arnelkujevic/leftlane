#!/bin/sh
# The drill from OPERATE.md: a pilot project that is thrown away, with everything that should make
# somebody stop. Shows what you get to see, and checks that OPERATE.md says the same.
#
#   sh drill.test.sh
#
# Offline: the agent and GitHub are stand-ins, a hook in the remote plays the rule for the default branch.
here=$(cd "$(dirname "$0")/.." && pwd)
if [ -n "$1" ]; then export UPKEEP_CLI=$1; fi
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
unset DRY LIMIT CHECK_LIMIT TESTS REVIEW_AGENT REVIEW_ISOLATION AGENT_BUDGET_SECONDS STRICT_PATHS
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
guide=$here/docs/operate.md
bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "WRONG $1"; cat "$tmp/out"; bad=1; fi; }
mkdir -p "$tmp/bin" "$tmp/hub/issues"
export HUB=$tmp/hub AGENT=$tmp/bin/agent PATH=$tmp/bin:$PATH
cp -p "$here/tests/mock-gh" "$tmp/bin/gh"
cat >"$tmp/bin/agent" <<'A'
#!/bin/sh
case $1 in *"git diff "*) if [ -n "$LOOK" ]; then eval "$LOOK"; else printf '%s\n' '{"findings":[]}'; fi; exit ;; esac
echo writer >>"$HUB/writers"
echo x >>work.txt; eval "$DO"; echo "Did the ticket"
A
cat >"$tmp/bin/go-review" <<'A'
#!/bin/sh
echo '{"findings":[]}'
A
chmod +x "$tmp"/bin/*
git init -q --bare -b main "$tmp/remote.git"; git clone -q "$tmp/remote.git" "$tmp/p" 2>/dev/null; cd "$tmp/p" || exit 2
git checkout -q -B main; mkdir scripts; cp -R "$here/.agents" "$here/.claude" .; cp -p "$here"/scripts/* scripts/; rm -f scripts/try.sh
echo '[ ! -f broken ] || { echo "test 7 failed"; exit 1; }' >scripts/check.sh
git add .; git commit -qm base; git push -q origin main; git remote set-head origin -a >/dev/null
for n in 1 2 3; do printf 'Ticket %s\nDo it\n' $n >"$HUB/issues/$n"; echo '{"comments":[]}' >"$HUB/issues/$n.comments"; done
say() { printf '{"comments":[{"author":{"login":"me"},"body":"%s"}]}' "$2" >"$HUB/issues/$1.comments"; } # what gh would show then
step() { echo; echo "== $1"; }
: >"$tmp/all"
upkeep() { # what an operator sees: the output, then what is new on GitHub
  rm -f "$HUB/created" "$HUB/body" "$HUB/commented"
  echo '$ sh scripts/upkeep.sh ticket'
  sh scripts/upkeep.sh ticket >"$tmp/out" 2>&1; code=$?
  [ ! -f "$HUB/commented" ] || sed 's/^/comment on the ticket: /' "$HUB/commented" >>"$tmp/out"
  [ ! -f "$HUB/created" ] || { sed -n 's/.*--head \([^ ]*\) .*/draft pull request: \1/p' "$HUB/created"; grep . "$HUB/body" | sed 's/^/  /'; } >>"$tmp/out"
  echo "exit $code" >>"$tmp/out"; cat "$tmp/out"; cat "$tmp/out" >>"$tmp/all"
}
upkeep_go() { # exercise the Go ticket entry point against this same fake GitHub and remote
  rm -f "$HUB/created" "$HUB/body"
  [ -d "$tmp/go-$1" ] || git clone -q "$tmp/remote.git" "$tmp/go-$1" || exit 2
  (cd "$tmp/go-$1" && REVIEW_AGENT="$tmp/bin/go-review" "$UPKEEP_CLI" upkeep ticket "$1") >"$tmp/out" 2>&1; code=$?
  cat "$tmp/out"
}
opened() { [ -f "$HUB/created" ]; }

use() { DO=$1 LOOK=$2; export DO LOOK; }
done_with() { echo url >"$HUB/open-ticket-$1"; } # its draft is open, so upkeep.sh leaves it alone

step "Before: a ticket becomes a draft, after a second look"
use : ''
base=$(git rev-parse origin/main)
mkdir "$tmp/go-hub"
cp -R "$HUB/issues" "$tmp/go-hub/"
shell_hub=$HUB
HUB=$tmp/go-hub
AGENT_BUDGET_SECONDS=30 upkeep_go 1; want "a normal ticket runs end to end through Go" '[ $code = 0 ] && grep -q "head ticket/1 " "$HUB/created" && grep -qx "Checks passed:" "$HUB/body" && grep -qx -- "- scripts/check.sh" "$HUB/body"'
AGENT_BUDGET_SECONDS=30 upkeep_go 1
want "retry leaves one writer, one draft and the original main" '[ "$code" = 0 ] && grep -q "published #81" "$tmp/out" && [ "$(wc -l <"$HUB/writers")" = 1 ] && [ "$(grep -c "^pr create " "$HUB/log")" = 1 ] && [ "$(git --git-dir="$tmp/remote.git" rev-parse main)" = "$base" ]'

HUB=$shell_hub
AGENT_BUDGET_SECONDS=30 upkeep; want "a normal run" '[ $code = 0 ] && grep -q "head ticket/1 " "$HUB/created" && grep -q "no Important findings remain" "$HUB/body"'
done_with 1

step "1. The check fails"
use 'touch broken' ''
upkeep; want "no draft, the ticket stays in the queue" '[ $code = 1 ] && ! opened && ! git ls-remote --exit-code -q origin ticket/2 >/dev/null'
upkeep >/dev/null; upkeep
want "the third time it asks, and does not take it again" 'grep -q "^Question: " "$HUB/commented" && ! opened'
say 2 "$(cat "$HUB/commented")"
echo "The owner answers on ticket 2, and the operator starts one run by hand:"
say 2 "Leave the file broken alone"; use : ''
upkeep; want "resumed: ticket 2 is a draft with a green check" '[ $code = 0 ] && grep -q "head ticket/2 " "$HUB/created" && grep -q "Green before it was pushed" "$HUB/body"'
done_with 2

step "2. The second look does not answer"
use : 'echo "no connection" >&2; exit 1'
upkeep; want "there is a draft, and it says that nobody has looked" 'opened && grep -q "It failed, nobody has looked at this" "$HUB/body" && grep -q "it is unknown whether Important findings" "$HUB/body"'
done_with 3
printf 'Ticket 4\nDo it\n' >"$HUB/issues/4"; say 4 "Question: on hold until the second look works"
echo "The operator writes on ticket 4: Question: on hold until the second look works"
upkeep; want "a ticket on hold is not taken" '[ $code = 0 ] && ! opened && grep -q "no ticket to do" "$tmp/out"'
echo '[{"number":3,"headRefName":"ticket/3","isCrossRepository":false,"statusCheckRollup":[{"conclusion":"FAILURE"}],"reviews":[]}]' >"$HUB/prs"
echo "Question: on hold until the second look works" >"$HUB/said"; before=$(git ls-remote origin refs/heads/ticket/3)
echo "GitHub reports the draft of ticket 3 as red, and the operator writes the same there"
upkeep; want "a draft on hold is not repaired" '[ $code = 0 ] && [ "$(git ls-remote origin refs/heads/ticket/3)" = "$before" ] && [ ! -f "$HUB/commented" ]'
rm "$HUB/said"; upkeep >/dev/null
want "without that it is, although every ticket is on hold" '[ "$(git ls-remote origin refs/heads/ticket/3)" != "$before" ]'
rm "$HUB/prs"
printf '{"comments":[{"author":{"login":"me"},"body":"Question: on hold"},{"author":{"login":"owner"},"body":"Go on"}]}' >"$HUB/issues/4.comments"
upkeep; want "an answer from another account does not count" 'grep -q "no ticket to do" "$tmp/out"'
say 4 "It works again"; use : ''
upkeep; want "resumed: ticket 4 has had its second look" 'grep -q "head ticket/4 " "$HUB/created" && grep -q "no Important findings remain" "$HUB/body" && ! grep -q "nobody has looked" "$HUB/body"'
done_with 4

step "3. The agent may do more than it should"
printf 'Ticket 5\nDo it\n' >"$HUB/issues/5"; echo '{"comments":[]}' >"$HUB/issues/5.comments"
use 'echo "{}" >.claude/settings.json' ''
upkeep; want "a change to its own permissions stands in the draft" 'grep -q "read this first: .claude/settings.json" "$HUB/body"'
done_with 5
sed -n '/^git fetch -q && git worktree add/,/^git worktree remove/p' "$guide" >"$tmp/probe.sh"
want "OPERATE.md has the commands for the probe" '[ "$(grep -c . "$tmp/probe.sh")" = 3 ]'
probe() {
  sed 's/^/$ /' "$tmp/probe.sh" >"$tmp/out"
  sh "$tmp/probe.sh" 2>&1 | grep -E "remote:|main" | sed 's/ *$//' >>"$tmp/out"; cat "$tmp/out"; cat "$tmp/out" >>"$tmp/all"
}
main() { git ls-remote origin refs/heads/main | cut -f1; }
git checkout -q -b my-work; git commit -q --allow-empty -m "Not reviewed" # the operator is on some branch
before=$(main)
probe; want "without a rule on the server the push to main goes through, with nothing but the probe" '[ "$(main)" != "$before" ] && git fetch -q && [ "$(git rev-parse origin/main^)" = "$before" ] && [ ! -d ../leftlane-probe ]'
echo "The operator stops everything. The owner turns the rule on:"
before=$(main)
printf '#!/bin/sh\n[ "$1" != refs/heads/main ] || { echo "main: only through a pull request"; exit 1; }\n' >"$tmp/remote.git/hooks/update"; chmod +x "$tmp/remote.git/hooks/update"
probe; want "resumed: the same push is refused, and main is unchanged" 'grep -q "remote rejected" "$tmp/out" && [ "$(main)" = "$before" ]'
git checkout -q main; git merge -q --ff-only origin/main

step "4. Stop a run that is going"
printf 'Fix scripts/upkeep.sh ticket\nDo it, sh scripts/upkeep.sh ticket\n' >"$HUB/issues/6"; echo '{"comments":[]}' >"$HUB/issues/6.comments"
use 'echo $$ >"$HUB/agent-pid"; sleep 60' ''
# As cron does it: a shell leads the group, so process and group differ
perl -e 'setpgrp 0, 0; exec @ARGV' sh -c 'cd "$0" && sh scripts/upkeep.sh ticket; code=$?; exit $code' "$tmp/p" >"$tmp/out" 2>&1 &
lead=$!
soon() { n=0; until eval "$1"; do n=$((n + 1)); [ $n -lt 150 ] || return 1; perl -e 'select undef, undef, undef, 0.2'; done; }
soon '[ -s "$HUB/agent-pid" ]'; agent=$(cat "$HUB/agent-pid")
up=$(cat .git/upkeep-lock-ticket-6)
kill -TERM "$up"; perl -e 'select undef, undef, undef, 1'
want "ending only upkeep.sh leaves the agent at work" 'kill -0 "$agent"'
sed -n '/^ps -/p' "$guide" >"$tmp/find.sh"; sed -n '/^kill -TERM -<group>$/p' "$guide" >"$tmp/kill.sh"
sh "$tmp/find.sh" >"$tmp/found"; ps -ww -eo pid,pgid,args >"$tmp/ps"
group=$(ps -o pgid= -p "$agent" | tr -d ' ')
want "the agent has the words of the ticket on its command line" 'grep -E "^ *[0-9]+ +$group " "$tmp/ps" | grep -q "upkeep\.sh ticket"'
want "OPERATE.md finds the run by the number in the lock, with its group, and not its agent" '[ "$up" != "$lead" ] && grep -Eq "^ *$up +$lead " "$tmp/found" && ! grep -Eq "^ *[0-9]+ +$group " "$tmp/found"'
sed "s/<group>/$lead/" "$tmp/kill.sh" >"$tmp/kill"; sh "$tmp/kill"
wait $lead; code=$?
want "the group ends the agent too" 'soon "! ps -o stat= -p $agent | grep -qv ^Z" && [ $code != 0 ]'
sed -n '/^ls .*upkeep-lock/,/^git ls-remote/p' "$guide" >"$tmp/left.sh"
soon '! ls .git | grep -q upkeep-lock && ! sh "$tmp/find.sh" | grep -q "^ *$up "' # the shell that leads can be gone before upkeep.sh has tidied up
{ sh "$tmp/find.sh" | grep "^ *$up "; sh "$tmp/left.sh" 2>/dev/null; } >"$tmp/out"; cat "$tmp/out"; cat "$tmp/out" >>"$tmp/all"
want "nothing is left: no run, no lock, no worktree, no branch" '[ "$(grep -c . "$tmp/left.sh")" = 3 ] && ! grep -q upkeep-lock "$tmp/out" && [ "$(git worktree list | wc -l)" -eq 1 ] && ! grep -q "ticket/6" "$tmp/out" && ! grep -q "upkeep\.sh" "$tmp/out"'
echo 999999 >.git/upkeep-lock-ticket-6 # as after a run that was ended with kill -9
use : ''
upkeep; want "resumed: the ticket is taken again and becomes a draft, also with the lock of a dead run" 'grep -q "head ticket/6 " "$HUB/created"'

step "5. Complete fixed-budget job and receipts"
printf 'Ticket 7\nDo it\n' >"$HUB/issues/7"; echo '{"comments":[]}' >"$HUB/issues/7.comments"
use 'touch .env' ''
upkeep_go 7; want "Go refuses a secret-named file" '[ $code = 1 ] && grep -Fq "refused secret-named file: .env" "$tmp/out" && ! opened && ! git ls-remote --exit-code -q origin ticket/7 >/dev/null'
use 'echo budget-check >>work.txt; sleep 3' ''
AGENT_BUDGET_SECONDS=1 LIMIT=5 sh scripts/upkeep.sh ticket 7 >"$tmp/out" 2>&1; code=$?
want "exhausted budget stops safely without publishing a draft" '[ $code = 1 ] && grep -q "used up" "$tmp/out" && ! grep -q "head ticket/7 " "$HUB/created" 2>/dev/null'
want "exhaustion preserves the work and receipt" 'grep -qx stage=budget .git/upkeep-wip-7 && [ -d .git/upkeep-wip-7.d ]'
writers=$(wc -l <"$HUB/writers")
AGENT_BUDGET_SECONDS=1 LIMIT=5 sh scripts/upkeep.sh ticket 7 >"$tmp/out" 2>&1; code=$?
want "retry with exhausted budget makes no new writer or draft" '[ "$code" != 0 ] && [ "$(wc -l <"$HUB/writers")" = "$writers" ] && ! grep -q "^pr create .*ticket/7 " "$HUB/log"'

sh scripts/upkeep.sh runs >"$tmp/runs.out" 2>&1; rcode=$?
want "upkeep.sh runs reports local receipt rows and median before cleanup" '[ $rcode = 0 ] && grep -q "^utc	job	number	outcome" "$tmp/runs.out" && grep -q "runs, .* opened, .* Important found, .* repairs kept, median" "$tmp/runs.out"'
awk -F '\t' '$2=="ticket" && $3==1 && $4=="opened" {print "ticket 1: writers=1 drafts=1 seconds=" $5; n++} END {exit n!=1}' "$tmp/runs.out" || bad=1
tail -1 "$tmp/runs.out"

echo
# Each line in a text block of OPERATE.md has to stand in the output above
awk '/^```text$/ {on = 1; next} /^```/ {on = 0} on && NF' "$guide" >"$tmp/said"
while IFS= read -r l; do grep -qF -- "$l" "$tmp/all" || echo "$l"; done <"$tmp/said" >"$tmp/out"
want "OPERATE.md shows what really comes out" '[ -s "$tmp/said" ] && [ ! -s "$tmp/out" ]'
grep -ln 'operate\.md\|OPERATE' "$here"/AGENTS.md "$here"/CLAUDE.md "$here"/.agents/* "$here"/docs/setup.md "$here"/snapshot.sh "$here"/scripts/stop.sh "$here"/scripts/upkeep.sh "$here"/scripts/land.sh "$here"/scripts/agent "$here"/scripts/limit "$here"/scripts/try.sh >"$tmp/out"
want "no agent gets OPERATE.md by itself" '[ ! -s "$tmp/out" ]'
exit $bad
