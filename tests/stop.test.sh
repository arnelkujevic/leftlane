#!/bin/sh
# Tests scripts/stop.sh and scripts/limit. Needs git, jq and perl.
here=$(cd "$(dirname "$0")/.." && pwd)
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
stop trunc; want "red: long output without failure marker is truncated and keeps the last line" 'is ".decision == \"block\" and (.reason | utf8bytelength <= 8200 and contains(\"omitted\") and contains(\"very last line\"))"'
perl -e 'print "setup ok\nFAIL  first_assertion: expected 200 got 500\n  detail line\n"; print "teardown $_ " . ("t" x 110) . "\n" for 1..90; print "final diagnostic: 1 failed\n"' >out
stop buried; want "red: buried failing assertion before long teardown keeps command, first failure, gap marker and final diagnostic" 'is ".decision == \"block\" and (.reason | utf8bytelength <= 8200 and contains(\"scripts/check.sh\") and contains(\"FAIL  first_assertion: expected 200 got 500\") and contains(\"omitted\") and contains(\"final diagnostic: 1 failed\"))"'
want "buried failure leaves no persistent log" '[ -z "$(find .git/agent-check -type f ! -name "tries-*" ! -name green)" ]'
printf 'FAIL  short_assertion: expected 1 got 2\nfinal short diagnostic\n' >out
stop short; want "red: short log is kept intact without a gap marker" 'is ".decision == \"block\" and (.reason | contains(\"FAIL  short_assertion: expected 1 got 2\") and contains(\"final short diagnostic\") and (contains(\"omitted\") | not))"'
perl -e 'print "FAIL: single_line_assertion " . ("x" x 9500) . " single_line_end"' >out
stop oneline; want "red: single long line keeps first failure, gap marker and end within limit" 'is ".decision == \"block\" and (.reason | utf8bytelength <= 8200 and contains(\"FAIL: single_line_assertion\") and contains(\"omitted\") and contains(\"single_line_end\"))"'
perl -e 'print "FAIL  utf8_assertion: üñîçødé\n"; print(("€" x 40) . "\n") for 1..90; print "utf8 final: 日本語\n"' >out
stop utf8; want "red: long UTF-8 log stays valid UTF-8 and keeps first failure and final diagnostic" 'is ".decision == \"block\" and (.reason | utf8bytelength <= 8200 and contains(\"FAIL  utf8_assertion: üñîçødé\") and contains(\"omitted\") and contains(\"utf8 final: 日本語\"))"'
perl -e 'print "installing NoException helper\ncompiling HttpException.java\n"; print "setup $_ " . ("s" x 110) . "\n" for 1..65; print "FAIL  real_bug: expected 1 got 2\n"; print "teardown $_ " . ("t" x 110) . "\n" for 1..90; print "final_diag\n"' >out
stop exc; want "red: setup lines naming Exception do not hide the first real failure" 'is ".decision == \"block\" and (.reason | utf8bytelength <= 8200 and contains(\"FAIL  real_bug: expected 1 got 2\") and contains(\"omitted\") and contains(\"final_diag\"))"'
perl -e 'print "✖ node_test_failure (1.2ms)\n"; print "teardown $_ " . ("t" x 110) . "\n" for 1..90; print "node final diag\n"' >out
stop nodex; want "red: node --test heavy cross marker keeps first failure and final diagnostic" 'is ".decision == \"block\" and (.reason | utf8bytelength <= 8200 and contains(\"✖ node_test_failure\") and contains(\"omitted\") and contains(\"node final diag\"))"'
perl -e 'print "AssertionError: expected 0 errors got 1\n"; print "teardown $_ " . ("t" x 110) . "\n" for 1..90; print "assert final diag\n"' >out
stop zeroerr; want "red: AssertionError mentioning 0 errors is not masked by pass-summary guard" 'is ".decision == \"block\" and (.reason | utf8bytelength <= 8200 and contains(\"AssertionError: expected 0 errors got 1\") and contains(\"omitted\") and contains(\"assert final diag\"))"'
perl -e 'print "--- FAIL: test handles no errors (0.01s)\n"; print "teardown $_ " . ("t" x 110) . "\n" for 1..90; print "go final diag\n"' >out
stop noerr; want "red: --- FAIL mentioning no errors is not masked by pass-summary guard" 'is ".decision == \"block\" and (.reason | utf8bytelength <= 8200 and contains(\"--- FAIL: test handles no errors (0.01s)\") and contains(\"omitted\") and contains(\"go final diag\"))"'
perl -e 'print "{" . ("x" x 22000) . " REAL_BUG 1}\nred: lint\n"' >out
stop json; want "red: a long line before a short last line stays" 'is ".reason | utf8bytelength <= 8200 and contains(\"REAL_BUG 1\") and contains(\"red: lint\")"'
perl -e 'print "{" . ("x" x 22000) . " REAL_BUG 1}\nFAIL lint\n"' >out
stop jsonfail; want "red: a long line before a short last line stays, even if that line is a failure marker" 'is ".reason | utf8bytelength <= 8200 and contains(\"REAL_BUG 1\") and contains(\"FAIL lint\")"'
perl -e 'print "Cart.java:14: error: cannot find REAL_BUG\n"; print "w $_ " . ("w" x 110) . "\n" for 1..90; print "FAILURE: Build failed with an exception.\n"' >out
stop build; want "red: a closing summary does not hide the error before it" 'is ".reason | utf8bytelength <= 8200 and contains(\"REAL_BUG\") and contains(\"FAILURE: Build failed\")"'
perl -e 'print "s $_ " . ("s" x 236) . "\n" for 1..2; print "y" x 2300 . " AssertionError: REAL_BUG\n"; print "t $_ " . ("t" x 110) . "\n" for 1..90' >out
stop middle; want "red: a failure late in its line stays" 'is ".reason | utf8bytelength <= 8200 and contains(\"REAL_BUG\")"'
perl -e 'print "fatal: No names found, cannot describe anything.\n"; print "a $_ " . ("a" x 110) . "\n" for 1..90; print "src/a.ts: REAL_BUG 2\n"; print "b $_ " . ("b" x 110) . "\n" for 1..40' >out
stop early; want "red: a harmless first match leaves more room for the end" 'is ".reason | utf8bytelength <= 8200 and contains(\"No names found\") and contains(\"REAL_BUG 2\")"'
perl -e 'print "$_:5  error  Unexpected any, use a type that says more about it\n" for 1..200; print "\n✖ 200 problems (200 errors, 0 warnings)\n"' >out
stop lint; want "red: a match at the very end keeps what came before it" 'is ".reason | utf8bytelength <= 8200 and utf8bytelength > 7000 and contains(\"\n199:5  error\") and contains(\"200 problems\")"'
perl -e 'print "test_x ... ok (ValueError: bad)\nError: 0, Warning: 2\nhandles Exception: ok\n"; print "p $_ " . ("p" x 110) . "\n" for 1..60; print "FAIL  real_bug: expected 1 got 2\n"; print "t $_ " . ("t" x 110) . "\n" for 1..90' >out
stop weak; want "red: errors that passing tests print do not hide the failure" 'is ".reason | utf8bytelength <= 8200 and contains(\"FAIL  real_bug\")"'
perl -e 'print "a.b.c." x 20000 . "\n" . "assertion x " x 6000 . "\nend\n"' >out; began=$(date +%s)
stop slow; want "red: long lines without a failure are searched quickly" 'is ".decision == \"block\"" && [ $(($(date +%s) - began)) -lt 5 ]'
perl -e 'print "FAIL  before_hang: assertion failed\n"; print "teardown $_ " . ("t" x 110) . "\n" for 1..90; print "waiting before hang\n"' >out
rm red; touch hang; began=$(date +%s); export CHECK_LIMIT=1; stop three
want "a check that hangs is ended, and the agent told why" 'is ".reason | contains(\"did not finish in 1 seconds\")" && [ $(($(date +%s) - began)) -lt 10 ]'
want "a long hanging check keeps first failure, gap marker and final line within limit" 'is ".decision == \"block\" and (.reason | utf8bytelength <= 8200 and contains(\"scripts/check.sh\") and contains(\"FAIL  before_hang: assertion failed\") and contains(\"omitted\") and contains(\"waiting before hang\"))"'
unset CHECK_LIMIT; rm hang out
git update-ref refs/remotes/origin/main HEAD; rm file; before=$(runs)
stop; want "nothing changed since main: no check" '[ -z "$a" ] && [ "$(runs)" = "$before" ]'
echo '# easier' >>scripts/check.sh; stop
want "a changed check is not blocked, but named" 'is ".decision == null and (.systemMessage | contains(\"scripts/check.sh\"))"'
mkdir -p .agents; echo a rule >.agents/a.md; git add .agents; git commit -qm rule; git update-ref refs/remotes/origin/main HEAD; git mv .agents/a.md b.md; echo x >.agents/ü.md; stop
want "one that was renamed, and one with an umlaut, are named too" 'is ".systemMessage | contains(\".agents/a.md .agents/ü.md\")"'
rm .agents/ü.md; git reset -q --hard
echo x >AGENTS.md; echo x >CLAUDE.md; echo x >REVIEW.md; mkdir -p docs; echo x >docs/CODEOWNERS
echo '{}' >scripts/policy.json; echo true >scripts/render-policy.sh; stop
want "a change to the policy or its renderer is named" 'is ".systemMessage | contains(\"scripts/policy.json scripts/render-policy.sh\")"'
rm scripts/policy.json scripts/render-policy.sh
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

# A copied project can opt in without the kit on PATH. The pin lives outside the worktree.
pinned_hooks() (
  set -eu
  cd "$here"
  GOPROXY=off CGO_ENABLED=0 go build -trimpath -o "$tmp/resolver" ./cmd/leftlane
  package=$("$tmp/resolver" dist stage "$tmp")
  version=$(cat VERSION)
  store="$tmp/private store"
  mkdir "$store" "$tmp/copied project"
  cp "$package/SHA256SUMS" "$tmp/trusted"
  installed=$("$tmp/resolver" dist install "$package" "$store" "$version" "$tmp/trusted")
  cd "$tmp/copied project"
  git init -q -b main
  mkdir scripts
  cp -p "$here/scripts/stop.sh" scripts/
  cp -p "$here/.githooks/pre-push" .git/hooks/
  printf 'echo run >>../calls\n[ ! -f red ]\n' >scripts/check.sh
  git add scripts
  git commit -qm base
  old=$(git rev-parse HEAD)
  printf '%s\n' "$tmp/resolver" "$store" "$version" "$tmp/trusted" >.git/agent-cli
  for n in 1 2; do echo '{}' | sh scripts/stop.sh >"$tmp/reply"; test ! -s "$tmp/reply"; done
  test "$(wc -l <"$tmp/calls")" = 1
  touch red
  echo '{}' | sh scripts/stop.sh >"$tmp/reply"
  jq -e '.decision == "block"' "$tmp/reply" >/dev/null
  printf '%s%s\n' ghp_ 0123456789abcdef >marker
  git add marker
  git commit -qm synthetic
  git rm -q marker
  git commit -qm removed
  ref="refs/heads/topic $(git rev-parse HEAD) refs/heads/topic $old"
  if echo "$ref" | .git/hooks/pre-push origin unused 2>"$tmp/error"; then exit 1; fi
  grep -q 'key in commit' "$tmp/error"
  mv "$installed" "$tmp/away"
  if .git/hooks/pre-push origin unused </dev/null 2>"$tmp/error"; then exit 1; fi
  grep -q 'agent-cli' "$tmp/error"
  if echo '{}' | sh scripts/stop.sh >"$tmp/reply" 2>"$tmp/error"; then exit 1; fi
  jq -e '.decision == "block" and (.reason | contains("agent-cli"))' "$tmp/reply" >/dev/null
)
pinned_hooks >"$tmp/pinned" 2>&1
rc=$?; a=$(cat "$tmp/pinned")
want "copied pinned hooks cache green, reject intermediate keys and fail closed without the CLI" '[ "$rc" = 0 ]'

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

mkdir -p "$tmp/check/scripts" "$tmp/check/.githooks" "$tmp/check/tests"
cp -p "$here/scripts/check.sh" "$here/scripts/limit" "$tmp/check/scripts/"
cp -p "$here/.githooks/"* "$tmp/check/.githooks/"
cd "$tmp/check" || exit 2
git init -q -b main
printf 'echo ok\n' >tests/verify.test.sh
for t in land stop upkeep policy; do cp tests/verify.test.sh "tests/$t.test.sh"; done
printf '#!/bin/sh\n' >scripts/agent
echo '[bad](missing.md)' >doc.md
printf 'ghp_%s\n' '0123456789abcdef' >token.txt
git add .
a=$(sh scripts/check.sh 2>&1); code=$?
want "check.sh prints Fix: hints for broken links and keys" '[ $code != 0 ] && printf "%s\n" "$a" | awk "/^== files with a key in them/{s=\"k\"; next} /^== links/{s=\"l\"; next} /^== /{s=\"\"} s==\"k\" && /Fix:/{k=1} s==\"l\" && /Fix:/{l=1} END{exit !(k && l)}"'

# Written in two parts, so that this file does not look like one with a key
fake() { printf '%s%s\n' "$1" 0123456789abcdefghij; }
rm doc.md token.txt; git add -A
for k in sk-proj- xoxb- xoxp- ghp_ gho_; do
  fake $k >token.txt; a=$(sh scripts/check.sh 2>&1); want "check.sh finds a key that starts with $k" 'printf "%s" "$a" | grep -qx token.txt'
done
{ printf 'a\000b\n'; fake ghp_; } >token.txt; a=$(sh scripts/check.sh 2>&1)
want "check.sh finds a key in a binary file" 'printf "%s" "$a" | grep -qx token.txt'
pem() { printf '%s %s KEY-----%b' '-----BEGIN' PRIVATE "$1"; }
for after in '\n' '\\nMIIE'; do pem "$after" >token.txt; a=$(sh scripts/check.sh 2>&1); want "check.sh finds a private key, followed by $after" 'printf "%s" "$a" | grep -qx token.txt'; done
pem '\0000x' >token.txt; a=$(sh scripts/check.sh 2>&1); want "but not the name of one inside a program" '! printf "%s" "$a" | grep -qx token.txt'
rm token.txt; echo 'exit 1' >tests/land.test.sh; echo 'echo nothing' >tests/upkeep.test.sh; a=$(sh scripts/check.sh 2>&1)
want "check.sh names every test file that is red" 'printf "%s" "$a" | grep -q "^land.test.sh is red" && printf "%s" "$a" | grep -q "^upkeep.test.sh is red"'
echo 'exit 1' >tests/one-more.test.sh; echo 'exit 1' >tests/agents.test.sh; rm tests/verify.test.sh; a=$(sh scripts/check.sh 2>&1)
want "check.sh runs every other test file but agents.test.sh, and misses one that is gone" 'printf "%s" "$a" | grep -q "^one-more.test.sh is red" && printf "%s" "$a" | grep -q "^verify.test.sh is red" && ! printf "%s" "$a" | grep -q "^agents.test.sh"'
rm tests/one-more.test.sh tests/agents.test.sh

git init -q --bare "$tmp/remote.git"; git commit -qm base; git remote add o "$tmp/remote.git"; git checkout -q -b topic
push() { git add -A; git commit -q --no-verify -m x; a=$(git push o topic 2>&1); code=$?; git reset -q --hard HEAD~1; }
fake sk-proj- >token.txt; push; want "the push hook refuses an sk-proj- key" '[ $code != 0 ] && printf "%s" "$a" | grep -q "a key in commit"'
fake gho_ >token.txt; push; want "and the token gh logs in with" '[ $code != 0 ] && printf "%s" "$a" | grep -q "a key in commit"'
{ printf 'a\000b\n'; fake ghp_; } >token.bin; push; want "and one in a binary file" '[ $code != 0 ] && printf "%s" "$a" | grep -q "a key in commit"'
{ pem '\n'; } >k; push; want "and a private key" '[ $code != 0 ] && printf "%s" "$a" | grep -q "a key in commit"'
{ printf 'a\000b'; pem '\0000x\n'; } >fine.bin; push; want "but not a binary file without one" '[ $code = 0 ]'

# Regression tests for check.sh portable, templates, parity, and external_refs checks
mkdir -p "$tmp/lint/scripts" "$tmp/lint/.agents" "$tmp/lint/.claude" "$tmp/lint/.githooks" "$tmp/lint/tests"
cp -p "$here/scripts/check.sh" "$here/scripts/limit" "$tmp/lint/scripts/"
cp -p "$here/.githooks/"* "$tmp/lint/.githooks/"
cd "$tmp/lint" || exit 2
git init -q -b main
echo 'echo ok' >tests/verify.test.sh
for t in land stop upkeep policy; do cp tests/verify.test.sh "tests/$t.test.sh"; done
printf '#!/bin/sh\nsed %s "s/a/b/" f\n' -i >scripts/agent
printf '#!/bin/sh\nsed %s "s/a/b/" f\n' -i >tests/isolation-runner
echo 'leftlane leak' >.agents/note.md
printf 'See https://example.com/tool\n' >AGENTS.md
printf '{"permissions":{"deny":["Bash(git clean *)","Read(.env)","Bash(git -C * clean *)"]}}\n' >.claude/settings.json
printf '{"permission":{"bash":{"*":"allow"}}}\n' >opencode.json
git add -A
a=$(sh scripts/check.sh 2>&1); code=$?
want "check.sh portable catches GNU in-place sed" '[ $code != 0 ] && printf "%s" "$a" | grep -q "scripts/agent:2:"'
want "check.sh portable catches extensionless tests/isolation-runner" '[ $code != 0 ] && printf "%s" "$a" | grep -q "tests/isolation-runner:2:"'
want "check.sh templates catches repo leak" '[ $code != 0 ] && printf "%s" "$a" | grep -q "\.agents/note\.md:1:"'
want "check.sh names both missing shell rules, ignoring read rules" '[ $code != 0 ] && printf "%s\n" "$a" | grep -Fxq "git clean *" && printf "%s\n" "$a" | grep -Fxq "git -C * clean *" && ! printf "%s" "$a" | grep -q "Read("'
want "check.sh external_refs catches external URL" '[ $code != 0 ] && printf "%s" "$a" | grep -q "https://example.com/tool"'

cd "$tmp/check" || exit 2
for t in verify land upkeep; do cp tests/stop.test.sh "tests/$t.test.sh"; done
mkdir -p .claude
printf '{"permission":{"bash":{"git clean *":"deny","git -C * clean *":"deny"}}}\n' >opencode.json
echo '{"permissions":{"deny":["Bash(git clean *)"]}}' >.claude/settings.json
a=$(sh scripts/check.sh 2>&1); code=$?
want "extra opencode restrictions are allowed" '[ $code = 0 ]'
echo '{"permissions":{}}' >.claude/settings.json
a=$(sh scripts/check.sh 2>&1); code=$?
want "a missing deny list cannot pass as an empty comparison" '[ $code != 0 ] && printf "%s" "$a" | grep -Fq "Fix: check .claude/settings.json"'

printf '{"permissions":{"deny":["Bash(git clean *)"]}}\n' >.claude/settings.json
mkdir -p "$tmp/tr"
plain_out=$(sh scripts/check.sh 2>&1); plain_rc=$?
timed_out=$(SECRET_PROBE=do-not-log-123 LEFTLANE_TIMINGS="$tmp/tr" sh scripts/check.sh 2>&1); timed_rc=$?
want "LEFTLANE_TIMINGS leaves check.sh output and exit code identical" '[ "$plain_rc" = 0 ] && [ "$timed_rc" = 0 ] && [ "$plain_out" = "$timed_out" ]'
want "LEFTLANE_TIMINGS writes steps.tsv and suites.tsv without secret env values" '[ -s "$tmp/tr/steps.tsv" ] && [ -s "$tmp/tr/suites.tsv" ] && grep -q "^verify	" "$tmp/tr/suites.tsv" && ! grep -rq "do-not-log-123" "$tmp/tr"'
echo 'exit 1' >tests/land.test.sh
echo 'echo nothing' >tests/upkeep.test.sh
echo 'exit 124' >tests/policy.test.sh
rm -rf "$tmp/tr2"; mkdir -p "$tmp/tr2"
fail_out=$(LEFTLANE_TIMINGS="$tmp/tr2" sh scripts/check.sh 2>&1); fail_rc=$?
want "LEFTLANE_TIMINGS still fails on red, empty, and 124-timeout children and records exit codes" '[ "$fail_rc" != 0 ] && printf "%s\n" "$fail_out" | grep -q "^land.test.sh is red" && printf "%s\n" "$fail_out" | grep -q "^upkeep.test.sh is red" && printf "%s\n" "$fail_out" | grep -q "^policy.test.sh is red" && awk -F"\t" "\$1==\"land\" && \$5==1 && \$6==0 && \$7==1{l=1} \$1==\"upkeep\" && \$5==0 && \$6==0 && \$7==1{u=1} \$1==\"policy\" && \$5==124 && \$6==0 && \$7==1{p=1} END{exit !(l && u && p)}" "$tmp/tr2/suites.tsv"'
echo 'echo ok' >tests/land.test.sh; cp tests/land.test.sh tests/upkeep.test.sh; cp tests/land.test.sh tests/policy.test.sh

# verify.sh compares a project with this file, so it cannot see a rule that is missing here. check.sh parity covers opencode.json
for r in 'clean *' 'checkout -- .' 'restore .' 'stash drop *' 'stash clear*'; do
  for g in git 'git -C *'; do
    want ".claude/settings.json denies: $g $r" 'jq -e --arg r "Bash($g $r)" ".permissions.deny | index(\$r)" "$here/.claude/settings.json" >/dev/null'
  done
done
exit $bad
