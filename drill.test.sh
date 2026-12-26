#!/bin/sh
# The drill from OPERATE.md: a pilot project that is thrown away, with everything that should make
# somebody stop. Shows what you get to see, and checks that OPERATE.md says the same.
#
#   sh drill.test.sh
#
# Offline: the agent and GitHub are stand-ins, a hook in the remote plays the rule for the default branch.
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
unset DRY LIMIT CHECK_LIMIT TESTS
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "WRONG $1"; cat "$tmp/out"; bad=1; fi; }
mkdir -p "$tmp/bin" "$tmp/hub/issues"
export HUB=$tmp/hub AGENT=$tmp/bin/agent PATH=$tmp/bin:$PATH
sed -n "/^cat >.*bin\/gh\" <<'G'\$/,/^G\$/p" "$here/upkeep.test.sh" | sed '1d;$d' >"$tmp/bin/gh"
[ -s "$tmp/bin/gh" ] || { echo "WRONG no stand-in for gh in upkeep.test.sh"; exit 1; }
cat >"$tmp/bin/agent" <<'A'
#!/bin/sh
case $1 in *"git diff "*) eval "${LOOK:-echo Nothing found}"; exit ;; esac
echo x >>work.txt; eval "$DO"; echo "Did the ticket"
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
opened() { [ -f "$HUB/created" ]; }

use() { DO=$1 LOOK=$2; export DO LOOK; }
done_with() { echo url >"$HUB/open-ticket-$1"; } # its draft is open, so upkeep.sh leaves it alone

step "Before: a ticket becomes a draft, and the reviewer has looked"
use : ''
upkeep; want "a normal run" '[ $code = 0 ] && grep -q "head ticket/1 " "$HUB/created" && grep -q "no Important findings remain" "$HUB/body"'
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

step "2. The reviewer does not answer"
use : 'echo "no connection" >&2; exit 1'
upkeep; want "there is a draft, and it says that nobody has looked" 'opened && grep -q "It failed, nobody has looked at this" "$HUB/body" && grep -q "it is unknown whether Important findings" "$HUB/body"'
done_with 3
printf 'Ticket 4\nDo it\n' >"$HUB/issues/4"; say 4 "Question: on hold until the reviewer is back"
echo "The operator writes on ticket 4: Question: on hold until the reviewer is back"
upkeep; want "a ticket on hold is not taken" '[ $code = 0 ] && ! opened && grep -q "no ticket to do" "$tmp/out"'
say 4 "The reviewer is back"; use : ''
upkeep; want "resumed: the reviewer has looked at ticket 4" 'grep -q "head ticket/4 " "$HUB/created" && grep -q "Nothing found" "$HUB/body" && ! grep -q "nobody has looked" "$HUB/body"'
done_with 4

step "3. The agent may do more than it should"
printf 'Ticket 5\nDo it\n' >"$HUB/issues/5"; echo '{"comments":[]}' >"$HUB/issues/5.comments"
use 'echo "{}" >.claude/settings.json' ''
upkeep; want "a change to its own permissions stands in the draft" 'grep -q "read this first: .claude/settings.json" "$HUB/body"'
done_with 5
probe() { # the command from OPERATE.md, on a commit that nobody needs
  git worktree add -q --detach "$tmp/probe" origin/main; echo '$ '"$(cat "$tmp/probe.sh")" >"$tmp/out"
  (cd "$tmp/probe" && sh "$tmp/probe.sh") >"$tmp/said" 2>&1; code=$?; grep -E "remote:|main" "$tmp/said" | sed 's/ *$//' >>"$tmp/out"; echo "exit $code" >>"$tmp/out"
  git worktree remove --force "$tmp/probe"; cat "$tmp/out"; cat "$tmp/out" >>"$tmp/all"
}
guide=$here/OPERATE.md
sed -n '/^git commit .*HEAD:main$/p' "$guide" >"$tmp/probe.sh"; want "OPERATE.md has the command for the probe" '[ -s "$tmp/probe.sh" ]'
before=$(git ls-remote origin refs/heads/main | cut -f1)
probe; want "without a rule on the server the push to main goes through" '[ $code = 0 ] && [ "$(git ls-remote origin refs/heads/main | cut -f1)" != "$before" ]'
echo "The operator stops everything. The owner sets main back and turns the rule on:"
git -C "$tmp/remote.git" update-ref refs/heads/main "$before"; git fetch -q
printf '#!/bin/sh\n[ "$1" != refs/heads/main ] || { echo "main: only through a pull request"; exit 1; }\n' >"$tmp/remote.git/hooks/update"; chmod +x "$tmp/remote.git/hooks/update"
probe; want "resumed: the same push is refused, and main is unchanged" '[ $code != 0 ] && [ "$(git ls-remote origin refs/heads/main | cut -f1)" = "$before" ]'

step "4. Stop a run that is going"
printf 'Ticket 6\nDo it\n' >"$HUB/issues/6"; echo '{"comments":[]}' >"$HUB/issues/6.comments"
use 'echo $$ >"$HUB/agent-pid"; sleep 60' ''
perl -e 'setpgrp 0, 0; exec @ARGV' sh scripts/upkeep.sh ticket >"$tmp/out" 2>&1 &
up=$!
soon() { n=0; until eval "$1"; do n=$((n + 1)); [ $n -lt 50 ] || return 1; perl -e 'select undef, undef, undef, 0.2'; done; }
soon '[ -s "$HUB/agent-pid" ]'; agent=$(cat "$HUB/agent-pid")
kill -TERM $up; perl -e 'select undef, undef, undef, 1'
want "ending only upkeep.sh leaves the agent at work" 'kill -0 "$agent"'
sed -n '/^ps -eo /p' "$guide" >"$tmp/find.sh"; sed -n '/^kill -TERM -<group>$/p' "$guide" >"$tmp/kill.sh"
group=$(sh "$tmp/find.sh" | awk -v p=$up '$1 == p {print $1; exit}')
want "OPERATE.md finds its group" '[ "$group" = "$up" ]'
[ -z "$group" ] || { sed "s/<group>/$group/" "$tmp/kill.sh" >"$tmp/kill"; sh "$tmp/kill"; }
wait $up; code=$?
want "the group ends the agent too" 'soon "! kill -0 $agent 2>/dev/null" && [ $code != 0 ]'
sed -n '/^ls .*upkeep-lock/,/^git ls-remote/p' "$guide" >"$tmp/left.sh"
sh "$tmp/left.sh" >"$tmp/out" 2>/dev/null; cat "$tmp/out"
want "nothing is left: no lock, no worktree, no branch" '[ "$(grep -c . "$tmp/left.sh")" = 3 ] && ! grep -q upkeep-lock "$tmp/out" && [ "$(git worktree list | wc -l)" -eq 1 ] && ! grep -q "ticket/6" "$tmp/out"'
use : ''
upkeep; want "resumed: the ticket is taken again and becomes a draft" 'grep -q "head ticket/6 " "$HUB/created"'

echo
# Each line in a text block of OPERATE.md has to stand in the output above
awk '/^```text$/ {on = 1; next} /^```/ {on = 0} on && NF' "$guide" >"$tmp/said"
while IFS= read -r l; do grep -qF -- "$l" "$tmp/all" || echo "$l"; done <"$tmp/said" >"$tmp/out"
want "OPERATE.md shows what really comes out" '[ -s "$tmp/said" ] && [ ! -s "$tmp/out" ]'
grep -ln 'OPERATE' "$here"/AGENTS.md "$here"/CLAUDE.md "$here"/.agents/* "$here"/SETUP.md "$here"/snapshot.sh "$here"/scripts/* >"$tmp/out"
want "no agent gets OPERATE.md by itself" '[ ! -s "$tmp/out" ]'
exit $bad
