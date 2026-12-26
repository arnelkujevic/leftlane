#!/bin/sh
# Tests scripts/stop.sh and scripts/limit. Needs git, jq and perl.
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
mkdir -p "$tmp/p/scripts"; cd "$tmp/p" || exit 2
git init -q -b main
cp -p "$here/scripts/stop.sh" "$here/scripts/limit" scripts/
printf 'echo x >>../runs\ncat out 2>/dev/null\n[ ! -f ../slow ] || sleep 1\n[ ! -f hang ] || sleep 1000\n[ ! -f red ]\n' >scripts/check.sh
git add .; git commit -qm base

bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "FAIL  $1"; echo "$a"; bad=1; fi; }
stop() { a=$(echo "{\"session_id\":\"${1:-one}\",\"stop_hook_active\":false}" | sh scripts/stop.sh); }
runs() { wc -l <../runs 2>/dev/null | tr -d ' ' || echo 0; }
is() { printf '%s\n' "$a" | jq -e "$1" >/dev/null 2>&1; }

stop; stop; want "green: may stop, and the check runs only once" '[ -z "$a" ] && [ "$(runs)" = 1 ]'
echo new >file; stop; want "a new file: runs again" '[ "$(runs)" = 2 ]'
touch red; printf 'quote " backslash \\ tab\t umlaut \303\274 colour \033[31m\nlast line\n' >out
stop; want "red: sent back, with the output" 'is ".decision == \"block\" and (.reason | contains(\"quote \\\" backslash \\\\ tab\\t umlaut ü\") and contains(\"last line\"))"'
want "first red try: does not ask about a shared assumption" 'is ".reason | contains(\"assumption both shared\") | not"'
printf 'broken \377 byte\n' >out
stop; want "output that is not UTF-8 is still valid JSON" 'is ".decision == \"block\""'
want "second red try: only one fix has failed, does not ask either" 'is ".reason | contains(\"assumption both shared\") | not"'
stop
want "third red try: asks about the shared assumption" 'is ".reason | contains(\"assumption both shared\")"'
stop two; want "another session has tries of its own" 'is ".decision == \"block\""'
stop; want "after three tries: may stop, and says that it is red" 'is ".decision == null and (.systemMessage | contains(\"still red\"))"'
perl -e 'print "line $_ " . ("x" x 110) . "\n" for 1..99; print "very last line\n"' >out
stop trunc; want "red: long output is truncated and keeps the last line" 'is ".decision == \"block\" and (.reason | utf8bytelength <= 8200 and contains(\"very last line\"))"'
rm red out; touch hang; began=$(date +%s); export CHECK_LIMIT=1; stop three
want "a check that hangs is ended, and the agent told why" 'is ".reason | contains(\"did not finish in 1 seconds\")" && [ $(($(date +%s) - began)) -lt 10 ]'
unset CHECK_LIMIT; rm hang
git update-ref refs/remotes/origin/main HEAD; rm file; before=$(runs)
stop; want "nothing changed since main: no check" '[ -z "$a" ] && [ "$(runs)" = "$before" ]'
echo '# easier' >>scripts/check.sh; stop
want "a changed check is not blocked, but named" 'is ".decision == null and (.systemMessage | contains(\"scripts/check.sh\"))"'
mkdir -p .agents; echo a rule >.agents/a.md; git add .agents; git commit -qm rule; git update-ref refs/remotes/origin/main HEAD; git mv .agents/a.md b.md; echo x >.agents/ü.md; stop
want "one that was renamed, and one with an umlaut, are named too" 'is ".systemMessage | contains(\".agents/a.md .agents/ü.md\")"'
rm .agents/ü.md; git reset -q --hard
echo x >AGENTS.md; echo x >CLAUDE.md; echo x >REVIEW.md; mkdir -p docs; echo x >docs/CODEOWNERS; stop
want "changed rule and owner files are named too" 'is ".systemMessage | contains(\"AGENTS.md CLAUDE.md REVIEW.md docs/CODEOWNERS\")"'
rm -rf AGENTS.md CLAUDE.md REVIEW.md docs; git reset -q --hard
printf 'echo "try failed"\n[ ! -f try_hang ] || { echo "waiting for port 5"; sleep 1000; }\n[ ! -f try_red ]\n' >scripts/try.sh
touch try_red; stop try1
want "red try.sh: sent back, with the output" 'is ".decision == \"block\" and (.reason | contains(\"scripts/try.sh\") and contains(\"try failed\"))"'
rm try_red; touch try_hang; began=$(date +%s); export CHECK_LIMIT=1; stop try2
want "try.sh that hangs is ended, and the agent told why" 'is ".reason | contains(\"scripts/try.sh did not finish in 1 seconds\") and contains(\"waiting for port 5\")" && [ $(($(date +%s) - began)) -lt 10 ]'
unset CHECK_LIMIT; rm try_hang; stop try3
want "green try.sh: may stop, and its output is shown" 'is ".decision == null and (.systemMessage | contains(\"try failed\"))"'
echo x >AGENTS.md; stop try4
want "with a changed rule, both are said" 'is ".systemMessage | contains(\"try failed\") and contains(\"what decides that: AGENTS.md\")"'
rm AGENTS.md; touch tool; chmod +x tool; stop mode; was=$(runs); chmod -x tool; stop mode
want "a new file that is no longer executable: runs again" '[ "$(runs)" -gt "$was" ]'
echo same >one; echo same >two; ln -s one link; stop mode; was=$(runs); ln -sf two link; stop mode
want "a new link that points somewhere else: runs again" '[ "$(runs)" -gt "$was" ]'
rm tool one two link
rm scripts/try.sh

touch ../slow red
(echo '{"session_id":"race","stop_hook_active":false}' | sh scripts/stop.sh >/dev/null) &
pid=$!; sleep 0.2; rm red; wait $pid; rm ../slow
touch red; stop race2
want "a file changed mid-check does not stamp the broken state as green" 'is ".decision == \"block\""'
rm red

limit() { a=$(perl scripts/limit "$@" 2>&1); code=$?; }
limit 5 sh -c 'exit 7'; want "limit passes the exit code on" '[ $code = 7 ]'
limit 5 no-such-program; want "limit: a missing program is 127" '[ $code = 127 ]'
limit 1 sh -c 'trap "" TERM; echo $$ >../pid; sleep 1000 & echo $! >>../pid; wait; sleep 1000'
want "limit: 124, and even what ignores TERM is gone" '[ $code = 124 ] && ! ps -o stat= -p "$(paste -sd , ../pid)" | grep -v Z'
limit nonsense true; want "limit wants a number" '[ $code != 0 ]'
before=$(date +%s); limit 30 sh -c 'echo "$LIMIT_DEADLINE"'
want "limit exposes LIMIT_DEADLINE as an epoch >= now" '[ $code = 0 ] && case $a in ""|*[!0-9]*) false ;; *) [ "$a" -ge "$before" ] ;; esac'

mkdir -p "$tmp/links/.agents"; cd "$tmp/links" || exit 2
echo '[ok](present.md)' >present.md
echo '[bad](missing.md)' >root.md
links_fn=$(sed -n '/^links()/,/^}/p' "$here/scripts/check.sh")
a=$(sh -c "$links_fn; links" 2>&1); code=$?
want "check.sh links fails on a broken root markdown link" '[ $code != 0 ] && printf "%s" "$a" | grep -q "root.md: missing.md does not exist"'
rm root.md
echo '[bad](missing.md)' >.agents/note.md
a=$(sh -c "$links_fn; links" 2>&1); code=$?
want "check.sh links fails on a broken .agents/*.md link" '[ $code != 0 ] && printf "%s" "$a" | grep -q ".agents/note.md: missing.md does not exist"'
rm .agents/note.md
echo '[rel](sibling.md)' >.agents/note.md; echo x >.agents/sibling.md
echo '[root](present.md)' >.agents/note2.md
a=$(sh -c "$links_fn; links" 2>&1); code=$?
want "check.sh links resolves .agents/*.md links against dirname or repo root" '[ $code = 0 ]'

mkdir -p "$tmp/check/scripts" "$tmp/check/.githooks"
cp -p "$here/scripts/check.sh" "$here/scripts/limit" "$tmp/check/scripts/"
cp -p "$here/.githooks/"* "$tmp/check/.githooks/"
cd "$tmp/check" || exit 2
git init -q -b main
printf 'echo ok\n' >verify.test.sh
for t in land stop upkeep; do cp verify.test.sh "$t.test.sh"; done
printf '#!/bin/sh\n' >scripts/agent
echo '[bad](missing.md)' >doc.md
printf 'ghp_%s\n' '0123456789abcdef' >token.txt
git add .
a=$(sh scripts/check.sh 2>&1); code=$?
want "check.sh prints Fix: hints for broken links and keys" '[ $code != 0 ] && printf "%s\n" "$a" | awk "/^== files with a key in them/{s=\"k\"; next} /^== links/{s=\"l\"; next} /^== /{s=\"\"} s==\"k\" && /Fix:/{k=1} s==\"l\" && /Fix:/{l=1} END{exit !(k && l)}"'

# Written in two parts, so that this file does not look like one with a key
fake() { printf '%s%s\n' "$1" 0123456789abcdefghij; }
rm doc.md token.txt; git add -A
for k in sk-proj- xoxb- xoxp- ghp_; do
  fake $k >token.txt; a=$(sh scripts/check.sh 2>&1); want "check.sh finds a key that starts with $k" 'printf "%s" "$a" | grep -qx token.txt'
done
{ printf 'a\000b\n'; fake ghp_; } >token.txt; a=$(sh scripts/check.sh 2>&1)
want "check.sh finds a key in a binary file" 'printf "%s" "$a" | grep -qx token.txt'
pem() { printf '%s %s KEY-----%b' '-----BEGIN' PRIVATE "$1"; }
for after in '\n' '\\nMIIE'; do pem "$after" >token.txt; a=$(sh scripts/check.sh 2>&1); want "check.sh finds a private key, followed by $after" 'printf "%s" "$a" | grep -qx token.txt'; done
pem '\0000x' >token.txt; a=$(sh scripts/check.sh 2>&1); want "but not the name of one inside a program" '! printf "%s" "$a" | grep -qx token.txt'
rm token.txt; echo 'exit 1' >land.test.sh; echo 'echo nothing' >upkeep.test.sh; a=$(sh scripts/check.sh 2>&1)
want "check.sh names every test file that is red" 'printf "%s" "$a" | grep -q "^land.test.sh is red" && printf "%s" "$a" | grep -q "^upkeep.test.sh is red"'
echo 'exit 1' >one-more.test.sh; echo 'exit 1' >agents.test.sh; rm verify.test.sh; a=$(sh scripts/check.sh 2>&1)
want "check.sh runs every other test file but agents.test.sh, and misses one that is gone" 'printf "%s" "$a" | grep -q "^one-more.test.sh is red" && printf "%s" "$a" | grep -q "^verify.test.sh is red" && ! printf "%s" "$a" | grep -q "^agents.test.sh"'
rm one-more.test.sh agents.test.sh

git init -q --bare "$tmp/remote.git"; git commit -qm base; git remote add o "$tmp/remote.git"; git checkout -q -b topic
push() { git add -A; git commit -q --no-verify -m x; a=$(git push o topic 2>&1); code=$?; git reset -q --hard HEAD~1; }
fake sk-proj- >token.txt; push; want "the push hook refuses an sk-proj- key" '[ $code != 0 ] && printf "%s" "$a" | grep -q "a key in commit"'
{ printf 'a\000b\n'; fake ghp_; } >token.bin; push; want "and one in a binary file" '[ $code != 0 ] && printf "%s" "$a" | grep -q "a key in commit"'
{ pem '\n'; } >k; push; want "and a private key" '[ $code != 0 ] && printf "%s" "$a" | grep -q "a key in commit"'
{ printf 'a\000b'; pem '\0000x\n'; } >fine.bin; push; want "but not a binary file without one" '[ $code = 0 ]'

# Regression tests for check.sh portable, templates, parity, and external_refs checks
mkdir -p "$tmp/lint/scripts" "$tmp/lint/.agents" "$tmp/lint/.claude" "$tmp/lint/.githooks"
cp -p "$here/scripts/check.sh" "$here/scripts/limit" "$tmp/lint/scripts/"
cp -p "$here/.githooks/"* "$tmp/lint/.githooks/"
cd "$tmp/lint" || exit 2
git init -q -b main
echo 'echo ok' >verify.test.sh
for t in land stop upkeep; do cp verify.test.sh "$t.test.sh"; done
printf '#!/bin/sh\nsed %s "s/a/b/" f\n' -i >scripts/agent
echo 'leftlane leak' >.agents/note.md
printf 'See https://example.com/tool\n' >AGENTS.md
printf '#!/bin/sh\ngrep -E '\''^(a)$'\'' x\n' >scripts/stop.sh
printf '#!/bin/sh\ntests='\''^a$'\''\ngate=$(git diff | grep -E '\''^(b)$'\'')\n' >scripts/upkeep.sh
printf '#!/bin/sh\ntests='\''^b$'\''\n' >scripts/land.sh
printf '{"permissions":{"deny":["Bash(git clean *)"]}}\n' >.claude/settings.json
printf '{"permission":{"bash":{"*":"allow"}}}\n' >opencode.json
git add -A
a=$(sh scripts/check.sh 2>&1); code=$?
want "check.sh portable catches GNU in-place sed" '[ $code != 0 ] && printf "%s" "$a" | grep -q "scripts/agent:2:"'
want "check.sh templates catches repo leak" '[ $code != 0 ] && printf "%s" "$a" | grep -q "\.agents/note\.md:1:"'
want "check.sh parity catches gate regex drift" '[ $code != 0 ] && printf "%s" "$a" | grep -q "gate-file regex differs"'
want "check.sh parity catches TESTS regex drift" '[ $code != 0 ] && printf "%s" "$a" | grep -q "TESTS regex differs"'
want "check.sh parity catches missing opencode deny rule" '[ $code != 0 ] && printf "%s" "$a" | grep -q "git clean \*"'
want "check.sh external_refs catches external URL" '[ $code != 0 ] && printf "%s" "$a" | grep -q "https://example.com/tool"'
exit $bad
