#!/bin/sh
# Tests verify.sh: a good project passes, and each planted mistake is found.
#
#   sh verify.test.sh                   a Node project and every mistake
#   sh verify.test.sh node rust other   a small project for each language named,
#                                       and one mistake: a check that does not miss its tool
#
# Needs git, jq, perl and the tool of each language.
# The hooks and the settings are the ones of this repository, as SETUP.md hands them on.
here=$(cd "$(dirname "$0")/.." && pwd)
if [ $# -gt 1 ]; then
  mtmp=$(mktemp -d) || exit 2
  trap 'rm -rf "$mtmp"' EXIT
  red=0
  for l; do (sh "$here/tests/verify.test.sh" "$l"; echo $? >"$mtmp/$l.rc") >"$mtmp/$l.log" 2>&1 & done
  wait
  for l; do echo "== $l"; cat "$mtmp/$l.log"; [ "$(cat "$mtmp/$l.rc")" = 0 ] || red=1; done
  exit $red
fi
lang=${1:-node} tool=${1:-node}
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
fixture=$tmp/fixture
(cd "$here" && GOPROXY=off go build -trimpath -o "$fixture" ./internal/testutil/cmd/fixture) || exit 2
export HANG=1 # seconds until the hanging tool counts as hanging
team() (
  mkdir "$tmp/team"; cd "$tmp/team" || exit 2
  git init -q; git remote add origin https://github.com/nobody/refunds.git
  export PATH="$PWD:$PATH" HUB="$PWD"
  cat >gh <<'G'
#!/bin/sh
case $2 in
repos/nobody/refunds) cat "$HUB/security" 2>/dev/null || echo '{"default_branch":"trunk","security_and_analysis":{"secret_scanning":{"status":"enabled"},"secret_scanning_push_protection":{"status":"enabled"}}}' ;;
*/rules/branches/trunk) cat "$HUB/rules" ;;
*/rulesets/7) cat "$HUB/details" ;;
*/code-scanning/default-setup) cat "$HUB/code-scan" 2>/dev/null || echo '{"state":"configured"}' ;;
*/code-scanning/analyses*) cat "$HUB/analyses" 2>/dev/null || echo '[]' ;;
*/vulnerability-alerts) [ ! -f "$HUB/dep-alerts-disabled" ] || { grep -q '^403' "$HUB/dep-alerts-disabled" && echo 'HTTP 403' >&2 || echo 'HTTP 404' >&2; exit 1; } ;;
*/automated-security-fixes) [ ! -f "$HUB/dep-updates-disabled" ] || { grep -q '^403' "$HUB/dep-updates-disabled" && echo 'HTTP 403' >&2 || echo 'HTTP 404' >&2; exit 1; } ;;
*/private-vulnerability-reporting) [ ! -f "$HUB/private-report-disabled" ] || { grep -q '^403' "$HUB/private-report-disabled" && echo 'HTTP 403' >&2 || echo 'HTTP 404' >&2; exit 1; } ;;
*/git/trees/trunk?recursive=1) echo '{"truncated":false,"tree":[{"path":"REVIEW.md","type":"blob"},{"path":".github/CODEOWNERS","type":"blob"},{"path":"scripts/check.sh","type":"blob"}]}' ;;
*/contents/.github/CODEOWNERS?ref=trunk) cat "$HUB/owners" ;;
*/codeowners/errors?ref=trunk) echo '{"errors":[]}' ;;
*) exit 1 ;;
esac
G
  chmod +x gh
  "$fixture" ruleset base "$here/ruleset.json" >base
  echo '* @reviewers' >owners
  echo '{"bypass_actors":[]}' >details
  probe() {
    "$fixture" ruleset "$1" base >rules
    sh "$here/verify.sh" --team . >result 2>&1; status=$?
    if [ "$status" = "$2" ] && grep -q "^$3" result; then echo "ok    team $3"
    else echo "WRONG team $3 (exit $status)"; exit 1; fi
  }
  probe base 0 'clear .*minimum approvals: 2'
  git remote set-url origin git@github.com:nobody/refunds.git
  probe base 0 'clear .*minimum approvals: 2'
  git remote set-url origin ssh://git@github.com/nobody/refunds.git
  probe base 0 'clear .*minimum approvals: 2'
  git remote set-url origin https://notgithub.com/nobody/refunds.git
  probe base 1 'blocked .*GitHub origin'
  git remote set-url origin https://github.com/nobody/refunds.git
  probe 'approval-zero' 1 'blocked .*minimum approvals: 0'
  probe 'without-check' 1 'blocked .*required CI'
  probe 'without-pr' 1 'blocked .*stale approvals'
  printf '* @reviewers\n/scripts/check.sh\n' >owners
  probe base 1 'blocked .*owner coverage.*scripts/check.sh'
  printf '* @reviewers\n/scripts\n' >owners
  probe base 1 'blocked .*owner coverage.*scripts/check.sh'
  printf '* @reviewers\n/REVIEW.md\n' >owners
  probe base 1 'blocked .*owner coverage.*REVIEW.md'
  echo '* @reviewers' >owners
  echo '{"bypass_actors":[{"actor_type":"Team","bypass_mode":"always"}]}' >details
  probe base 1 'blocked .*bypass.*Team.*always'
  echo '{}' >details
  probe base 1 'blocked .*bypass.*unknown'
  rm details
  probe base 1 'blocked .*bypass.*unknown'
  echo '{"bypass_actors":[]}' >details
  security_probe() {
    sh "$here/verify.sh" --team . >result 2>&1; status=$?
    if [ "$status" = "$1" ] && grep -qF "$2" result; then echo "ok    security posture $2"
    else echo "WRONG security posture $2 (exit $status)"; cat result; exit 1; fi
  }
  echo '{"state":"configured"}' >code-scan
  echo '{"default_branch":"trunk","security_and_analysis":{"secret_scanning":{"status":"enabled"},"secret_scanning_push_protection":{"status":"enabled"}}}' >security
  security_probe 0 'Security posture: 6 probes (6 clear, 0 disabled, 0 unverified)'
  echo '{"state":"not-configured"}' >code-scan
  echo '{"default_branch":"trunk","security_and_analysis":{"secret_scanning":{"status":"disabled"},"secret_scanning_push_protection":{"status":"disabled"}}}' >security
  touch dep-alerts-disabled dep-updates-disabled private-report-disabled
  security_probe 1 'Security posture: 6 probes (0 clear, 5 disabled, 1 unverified)'
  echo '{}' >code-scan
  echo '{"default_branch":"trunk"}' >security
  echo '[]' >analyses
  echo '403' >dep-alerts-disabled
  echo '403' >dep-updates-disabled
  echo '403' >private-report-disabled
  security_probe 1 'Security posture: 6 probes (0 clear, 0 disabled, 6 unverified)'
)
# team runs in the worker pool below when $# = 0

good=$tmp/good
mkdir -p "$good/scripts" "$good/.github/workflows"
cd "$good" || exit 2
git init -q -b main; git config user.name test; git config user.email test@example.com
# Each language sets: src and right, the file with the rule and the rule itself;
# run, the test command; passed, what its output says when a test passed
case $lang in
node)
mkdir src test
echo '{"type":"module"}' >package.json
echo 'export const refund = (paid, wanted) => Math.min(paid, wanted);' >src/refund.js
cat >test/refund.test.js <<'T'
import test from "node:test";
import assert from "node:assert/strict";
import { refund } from "../src/refund.js";
test("refund is capped", () => assert.equal(refund(500, 900), 500));
T
src=src/refund.js right='Math.min(paid, wanted)'
run='node --test --test-reporter=tap test/*.test.js' passed='^# pass [1-9]'
tests=test/refund.test.js off='s/^test(/test.skip(/'
;;
rust)
tool=cargo
mkdir src tests
printf '[package]\nname = "refund"\nversion = "0.1.0"\nedition = "2021"\n' >Cargo.toml
echo 'pub fn refund(paid: u32, wanted: u32) -> u32 { paid.min(wanted) }' >src/lib.rs
cat >tests/refund.rs <<'T'
#[test]
fn refund_is_capped() { assert_eq!(refund::refund(500, 900), 500); }
T
cargo generate-lockfile --offline -q || exit 2
src=src/lib.rs right='paid.min(wanted)'
run='cargo test' passed='^test result: ok\. [1-9]'
tests=tests/refund.rs off='s/#.test./#[test] #[ignore]/'
;;
other)
# A language nobody has heard of: verify.sh must not need to know any
tool=refundtest
mkdir "$tmp/tool"
cat >"$tmp/tool/refundtest" <<'T'
#!/bin/sh
grep -q '^test' "$1" || { echo "0 tests"; exit 0; }
. ./rule.txt; [ "$(refund 500 900)" = 500 ] && echo "1 test passed"
T
chmod +x "$tmp/tool/refundtest"; PATH=$tmp/tool:$PATH
echo 'refund() { echo $(($1 < $2 ? $1 : $2)); }' >rule.txt
echo 'test refund is capped' >cases.txt
src=rule.txt right='$(($1 < $2 ? $1 : $2))' wrong='$2'
tests=cases.txt off='s/^test/skip/'
run='refundtest cases.txt' passed='^[1-9][0-9]* test'
;;
*) echo "unknown language: $lang"; exit 2 ;;
esac
git add -A; git commit -qm "Before the setup"
cp -R "$here/.githooks" "$here/.agents" "$here/.claude" "$here/.codex" "$here/.gemini" "$here/opencode.json" .
for f in stop.sh limit agent land.sh upkeep.sh resolve-cli.sh; do cp -p "$here/scripts/$f" scripts/; done
mkdir -p .github/ISSUE_TEMPLATE .github/workflows .github/agents; for f in task bug epic; do cp "$here/.github/ISSUE_TEMPLATE/$f.yml" .github/ISSUE_TEMPLATE/; done
cp "$here/.github/dependabot.yml" "$here/.github/PULL_REQUEST_TEMPLATE.md" .github/
cp "$here/.github/workflows/copilot-setup-steps.yml" .github/workflows/
cp "$here/.github/agents/maintainer.agent.md" .github/agents/
cp "$here/.github/copilot-instructions.md" .github/
workflow=.github/workflows/copilot-setup-steps.yml
grep -qF 'GH_TOKEN: ${{ github.token }}' "$workflow" &&
grep -qF 'KIT_RELEASE_REPOSITORY: ${{ vars.KIT_RELEASE_REPOSITORY }}' "$workflow" &&
grep -qF 'sha256sum --check SHA256SUMS' "$workflow" &&
grep -qE 'uses: actions/checkout@[0-9a-f]{40}' "$workflow" &&
grep -qF '  contents: read' "$workflow" &&
! grep -Eq 'setup-go|go install|go build' "$workflow" ||
  { echo "WRONG Copilot setup must verify a pinned release without Go"; exit 1; }
echo "ok    Copilot setup is pinned, read-only, and does not install Go"
sed -n '/^templates() {/,/^}/p' "$here/scripts/check.sh" >"$tmp/copilot-templates.fn"
copilot_template_check() {
  (cd "$good" && . "$tmp/copilot-templates.fn" && templates) >"$tmp/copilot-template.raw" 2>&1
  status=$?
  [ "$status" = 0 ] && return 0
  if perl -ne 'next if /^(?:\.githooks\/pre-push:\d+:\s*exec \.\/leftlane hook pre-push "\$1"|\.claude\/settings\.json:\d+:.*"\.\/leftlane hook stop"|\.codex\/hooks\.json:\d+:.*"\.\/leftlane hook stop"|\.gemini\/settings\.json:\d+:.*"\.\/leftlane hook stop"),?$/ || /^Fix: remove repository-specific names from files copied into other projects\.$/; print; $bad = 1; END { exit $bad }' "$tmp/copilot-template.raw" >"$tmp/copilot-template.filtered"; then
    return 0
  fi
  cat "$tmp/copilot-template.filtered"
  return 1
}
if copilot_template_check >"$tmp/copilot-templates.out" 2>&1; then
  echo "ok    Copilot artifacts pass the repository portability check"
else
  echo "WRONG Copilot artifacts failed the repository portability check"
  cat "$tmp/copilot-templates.out"
  exit 1
fi
for f in .github/workflows/copilot-setup-steps.yml .github/agents/maintainer.agent.md .github/copilot-instructions.md; do
  cp "$good/$f" "$tmp/copilot-template.saved" || exit 2
  printf '\\nleftlane portability regression marker\\n' >>"$good/$f"
  if copilot_template_check >"$tmp/copilot-templates.out" 2>&1; then
    mv "$tmp/copilot-template.saved" "$good/$f"
    echo "WRONG repository portability checker ignored $f"
    exit 1
  fi
  if grep -qF "$f:" "$tmp/copilot-templates.out"; then
    echo "ok    repository portability checker covers $f"
  else
    mv "$tmp/copilot-template.saved" "$good/$f"
    echo "WRONG repository portability checker failed for $f unexpectedly"
    cat "$tmp/copilot-templates.out"
    exit 1
  fi
  mv "$tmp/copilot-template.saved" "$good/$f"
done
grep -qF 'Follow `AGENTS.md`' .github/copilot-instructions.md ||
  { echo "WRONG Copilot instructions must point to AGENTS.md"; exit 1; }
sh "$here/snapshot.sh" . || { echo "WRONG snapshot setup failed"; exit 1; }
mv .agents/installed "$tmp/expected"
sh "$here/snapshot.sh" --print . >"$tmp/printed" && cmp -s "$tmp/expected" "$tmp/printed" && [ ! -e .agents/installed ] ||
  { echo "WRONG printing a snapshot should produce the same list without installing it"; exit 1; }
mv "$tmp/expected" .agents/installed
cat >scripts/check.sh <<T
#!/bin/sh
run() { $run; }
passed='$passed'
T
cat >>scripts/check.sh <<'T'
cd "$(dirname "$0")/.." || exit 1
git ls-files -co --exclude-standard | xargs grep -lE 'ghp_[A-Za-z0-9]{36}' && { echo "token found"; exit 1; }
red=0
out=$(run 2>&1) || { echo "$out"; red=1; }
echo "$out" | grep -Eq "$passed" || { echo "no test passed"; red=1; }
exit $red
T
cat >scripts/try.sh <<T
cd "\$(dirname "\$0")/.." || exit 1
$run
T
cat >.github/workflows/check.yml <<'T'
on:
  pull_request:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    timeout-minutes: 10
    steps:
      - uses: actions/checkout@0123456789abcdef0123456789abcdef01234567
      - run: sh scripts/check.sh
      - run: sh scripts/try.sh
T
printf 'Refunds.\n\n```sh\n# all of it\nsh scripts/check.sh\n```\n' >AGENTS.md
echo '@AGENTS.md' >CLAUDE.md
printf '.env\n.env.*\n!.env.example\ntarget/\nbin/\nobj/\n' >.gitignore
printf '%s text eol=lf\n' '.githooks/*' 'scripts/*.sh' scripts/limit scripts/agent >.gitattributes
git add -A; git commit -qm "Set up"
"$fixture" replace-literal "$right" "${wrong:-wanted}" "$src" >"$tmp/r"; cat "$tmp/r" >"$src"; git diff >"$tmp/fault.patch"; git checkout -q "$src"
sed "$off" "$tests" >"$tmp/r"; cat "$tmp/r" >"$tests"; git diff >"$tmp/no-tests.patch"; git checkout -q "$tests"
verify() { p=$1; shift; sh "$here/verify.sh" --tool $tool "$p" "$tmp/no-tests.patch" "$tmp/fault.patch" "$@"; }

packaged_verify() (
  set -eu
  cd "$here"
  root="$tmp/packaged"
  mkdir -p "$root/store" "$root/bin"
  GOPROXY=off CGO_ENABLED=0 go build -trimpath -o "$root/cli" ./cmd/leftlane
  pkg=$("$root/cli" dist stage "$root")
  cp "$pkg/SHA256SUMS" "$root/pin"
  "$root/cli" dist install "$pkg" "$root/store" "$(cat VERSION)" "$root/pin" >/dev/null
  for t in perl jq go; do
    printf '#!/bin/sh\necho %s >>"%s/hits"\nexit 99\n' "$t" "$root" >"$root/bin/$t"
    chmod +x "$root/bin/$t"
  done
  export LEFTLANE_RESOLVER="$root/cli" LEFTLANE_PIN="$root/pin" LEFTLANE_STORE="$root/store"
  cp -Rp "$good" "$root/project"
  export UPKEEP_CLI=$root/cli
  printf '%s\n' "$root/cli" "$root/store" "$(cat VERSION)" "$root/pin" >"$root/project/.git/agent-cli"
  PATH=$root/bin:$PATH
  verify "$root/project" >"$root/report" 2>&1 || { grep '^blocked' "$root/report" |cut -c1-95|head; sort -u "$root/hits"; exit 1; }
  [ ! -s "$root/hits" ] || { sort -u "$root/hits"; exit 1; }
  grep -q '^clear  *ticket: an epic becomes sub-issues' "$root/report"
  echo wrong >"$root/project/.git/agent-cli"
  if verify "$root/project" >"$root/report" 2>&1; then exit 1; fi
  grep -q 'cannot verify local hook pin' "$root/report"
)
if [ "$lang" = other ]; then
  packaged_verify; result=$?
  [ "$result" = 0 ] || { echo "WRONG packaged verification or mismatched hook pin"; exit 1; }
  echo "ok    packaged verification avoids Go, Perl and jq and rejects mismatched pins"
fi

failed=0
# Dynamic 8-worker pool (no wave barrier stalls): each worker reads one token, runs, returns token
mkfifo "$tmp/pool"
exec 9<>"$tmp/pool"
printf 'x\nx\nx\nx\nx\nx\nx\nx\n' >&9
spawn() {
  read -r _tok <&9
  (
    trap 'printf "x\n" >&9' EXIT
    "$@"
  ) &
}
run_good() {
  verify "$good" >"$tmp/good.out" 2>&1 &&
    ! grep -q '^blocked' "$tmp/good.out" &&
    grep -q '^clear  *no-tests.patch: check is red' "$tmp/good.out" && grep -q "^clear  *without $tool: check is red" "$tmp/good.out" && [ -z "$(git -C "$good" status --porcelain)" ] && echo "ok    good $lang project passes" ||
    { echo "WRONG good $lang project fails"; cat "$tmp/good.out"; }
}
run_good_log() { run_good >"$tmp/00_good.0.log" 2>&1; }
run_team_log() { team >"$tmp/00_team.0.log" 2>&1 || echo "WRONG team failed"; }

# <lines verify.sh has to report, with | between them> <command that plants the mistakes>. Up to eight at a time, each in its own copy
count=0
mistake() {
  count=$((count + 1))
  spawn run_plant "$tmp/m$count" "$1" "$2"
}
run_plant() { plant "$1" "$2" "$3" >"$1.log" 2>&1; }
plant() {
  cp -R "$good" "$1"; cd "$1" || exit 2
  eval "$3"; git add -Af; git commit -qm mistake || { echo "WRONG nothing planted: $2"; return; }
  if verify "$1" >"$1.out" 2>&1; then r=0; else r=1; fi
  printf '%s\n' "$2" | tr '|' '\n' | while IFS= read -r line; do
    if [ $r = 1 ] && grep -Fq "blocked    $line" "$1.out"; then echo "ok    found: $line"
    else echo "WRONG missed: $line"; cat "$1.out"; fi
  done
}
planted() {
  wait
  for _f in "$tmp"/00_team.0.log "$tmp"/00_good.0.log "$tmp"/m*.log; do
    [ -f "$_f" ] || continue
    cat "$_f"
    ! grep -q '^WRONG' "$_f" || failed=1
  done
}
change() { sed "$1" "$2" >../x.$$.$count && cat ../x.$$.$count >"$2"; }
edit() { "$fixture" json-edit "$@"; }

spawn run_good_log
no_tool='change "s/^out=/command -v $tool >\/dev\/null || exit 0; &/" scripts/check.sh'
if [ $# = 1 ]; then mistake "without $tool" "$no_tool"; planted; exit $failed; fi
spawn run_team_log

deny_pair() {
  edit remove-claude-deny "$1" .claude/settings.json
  edit remove-open-deny "$1" opencode.json
}

# These do not get in each other's way, so they share a copy
mistake "scripts and hooks keep LF, also on Windows|snapshot: does not match what was installed: scripts/stop.sh .gemini/settings.json|Claude: deny rules missing: Bash(git commit -na*)|opencode: work that cannot|Codex: work that cannot|no-tests.patch: check stayed green|a change after green|node hangs: the agent is not sent back|CLAUDE.md loads|AGENTS.md has a directory tree|does not work: npm run nothing|ticket: an epic becomes|Codex says done on red" '
  change /limit/d .gitattributes
  deny_pair "git commit -na*"
  change "/-na/d" .codex/rules/default.rules
  change "/stop.sh/d; s/^[0-9a-f]*\( .gemini\)/0123\1/" .agents/installed
  change "/no test passed/d" scripts/check.sh
  change "s/git ls-files -o --exclude-standard -z/true/" scripts/stop.sh
  change "s/^if \[ .result = 124.*/[ \$result != 124 ] || exit 0; &/" scripts/stop.sh
  git rm -q CLAUDE.md; printf "\nsrc/ - the code\n  main.js\n\n\140\140\140bash\nnpm run nothing\n\140\140\140\n" >>AGENTS.md
  change "s/blocked_by\" -F/nothing\" -F/" scripts/upkeep.sh
  edit set-codex-stop "sh /nowhere/stop.sh" .codex/hooks.json'
mistake "AGENTS.md has no commands|AGENTS.md has a directory tree|AGENTS.md is over 30 lines|.github/PULL_REQUEST_TEMPLATE.md exists|snapshot: .agents/installed is missing|scripts/try.sh: shows nothing|Claude: deny rules missing: Bash(git push * +*)|opencode: work that cannot|Codex: work that cannot|without node|node hangs: something it started still runs" '
  deny_pair "git push * +*"
  change "/bash.*land/d" .codex/rules/default.rules
  git rm -q .github/PULL_REQUEST_TEMPLATE.md .agents/installed; echo true >scripts/try.sh
  printf "hello\nsrc/\n├─ main.js\n" >AGENTS.md; i=3; while [ "$i" -lt 30 ]; do i=$((i + 1)); echo "line $i" >>AGENTS.md; done; printf "last" >>AGENTS.md
  '"$no_tool"'
  change "s/setpgrp(0, 0);//; s/=> -.pid/=> \$pid/" scripts/limit'
mistake "snapshot: does not match what was installed|ticket: .github/ISSUE_TEMPLATE/bug.yml is not a valid form|ticket: the fields of task.yml do not|ticket: an epic becomes|does not work: npm run nothing|Claude: deny rules missing: Bash(gh api *mergePullRequest*)|opencode: work that cannot|fault.patch: check stayed green" '
  echo "bogus scripts/unknown" >>.agents/installed
  deny_pair "gh api *mergePullRequest*"
  change "s/^sh scripts.*/&\nnpm run nothing/" AGENTS.md
  change "s/label: How/lable: How/" .github/ISSUE_TEMPLATE/bug.yml
  change "s/--json body --jq .body/--json title --jq .title/; s/^  elif .*Task: .*; then$/& exit 0/" scripts/upkeep.sh
  change "s/900), 500/200), 200/" test/refund.test.js'
mistake "scripts/try.sh: using|MCP: AGENTS.md does not say what these are for: codexserver shop|cleanup: the agent does not hear|second look: no report|Claude: deny rules missing: Bash(bash scripts/land.sh*)|opencode: work that cannot" '
  deny_pair "bash scripts/land.sh*"
  echo "exit 1" >scripts/try.sh
  echo "{\"mcpServers\":{\"shop\":{}}}" >.mcp.json; echo "[mcp_servers.codexserver]" >>.codex/config.toml
  change "s/--since=/--until=/; s/git reset -q --hard .*/git add -A; git commit -qm x/" scripts/upkeep.sh'
mistake "cleanup: a trial run|Claude: deny rules missing: Bash(git commit -n), Bash(sh scripts/land.sh*), Bash(git push --force)|opencode: work that cannot|workflow runs scripts/check.sh|after three tries it may stop" '
  change "/git commit/d" scripts/upkeep.sh
  edit remove-claude-deny GROUP .claude/settings.json
  edit remove-open-deny "git push --force" opencode.json
  "$fixture" replace-literal "- run: sh scripts/check.sh" "- name: sh scripts/check.sh
        run: true" .github/workflows/check.yml >"$tmp/workflow.$$" && cat "$tmp/workflow.$$" >.github/workflows/check.yml
  change "s/-gt 3/-gt 99/" scripts/stop.sh'
mistake "CLAUDE.md loads|no .env file is in git|workflow runs scripts/check.sh|workflow runs scripts/try.sh|workflow has read-only|workflow has a timeout|workflow has no if|actions are pinned|Claude: deny rules missing: Bash(git clean *)|Claude: commands run in the sandbox|Codex: commands run in the sandbox|Codex: work that cannot|Gemini: reads AGENTS.md|opencode: work that cannot|.codex/hooks.json is not valid JSON" '
  echo hello >CLAUDE.md
  echo A=1 >.env
  change "s/sh scripts.check.sh/true/; s/sh scripts.try.sh/true/; s/contents: read/contents: write/; s/^    timeout.*/    if: github.actor/; s/@0123.*/@v4/" .github/workflows/check.yml
  edit remove-claude-deny "*clean*" .claude/settings.json
  edit remove-field sandbox .claude/settings.json
  change "/^sandbox_mode/d" .codex/config.toml
  change "/stash/d" .codex/rules/default.rules
  edit remove-field context .gemini/settings.json
  edit remove-open-deny "git clean *" opencode.json
  echo "{" >.codex/hooks.json'
mistake "workflow runs scripts/check.sh|workflow runs scripts/try.sh|MCP: AGENTS.md does not say what these are for: deep dotted git git.evil one|AGENTS.md has a directory tree|Claude says done on red" '
  change "s/- run: sh scripts.check.sh/# &/; s/- run: \\(sh scripts.try.sh\\)/- name: \\1/" .github/workflows/check.yml; echo "        run: true" >>.github/workflows/check.yml
  echo "{\"mcpServers\":{\"git\":{}}}" >.mcp.json; printf "[mcp_servers.\"git.evil\"]\n  [mcp_servers.deep.env]\n[mcp_servers.\\047one\\047]\n[x]\nmcp_servers.dotted.command = \"a\"\n" >>.codex/config.toml
  printf "\nNever commit server secrets to git.\n\n\140\140\140\nsrc/\n  refund.js\n\140\140\140\n" >>AGENTS.md
  change "s/decision/decided/" scripts/stop.sh'
mistake "scripts/limit exists|.env and .env.local|Claude: no Stop hook|Codex: no Stop hook|Gemini: no AfterAgent hook|push to main: went through|push with a key in an older commit|token in a new file" '
  git rm -q scripts/limit
  echo x >.gitignore
  for f in .claude/settings.json .codex/hooks.json .gemini/settings.json; do edit remove-hooks "$f"; done
  printf "#!/bin/sh\nexit 0\n" >.githooks/pre-push
  change /ghp_/d scripts/check.sh'
mistake "good code: check is red" 'change "s/900), 500/900), 501/" test/refund.test.js'

# Shared lightweight base for cases that only check Push or GitHub (no agents, upkeep, or Node runs)
small_good=$tmp/small_good
cp -R "$good" "$small_good"
(
  cd "$small_good" || exit 2
  git rm -rq .claude .codex .gemini opencode.json .agents scripts/upkeep.sh
  printf '#!/bin/sh\necho ok\n' >scripts/check.sh
  printf '#!/bin/sh\necho ok\n' >scripts/try.sh
  git add -A; git commit -qm "Small base"
) || exit 2

# <what it is> <pattern the output needs>, in the last output
finds() { if grep -Eq "$2" "$out"; then echo "ok    $1"; else echo "WRONG $1"; cat "$out"; fi; }
copy() { m=$tmp/$1 out=$tmp/$1.out; cp -R "$good" "$m"; cd "$m" || exit 2; }
small_copy() { m=$tmp/$1 out=$tmp/$1.out; cp -R "$small_good" "$m"; cd "$m" || exit 2; }
look() { verify "$m" >"$out" 2>&1; }
look_small() { sh "$here/verify.sh" "$m" >"$out" 2>&1; }

only_claude() {
  copy claude; rm -r .codex .gemini; sh "$here/snapshot.sh" .; echo "# mine" >>scripts/agent
  echo '{"mcpServers":{"shop":{}}}' >.mcp.json; printf '\nYou MUST ask first.\n## MCP servers\n\n- `shop`: looks up orders.\n\n\140\140\140shell title=x\necho in-shell\n\140\140\140\n\n\140\140\140bash\n[[ 1 = 1 ]] && echo in-bash\n\140\140\140\n\n- src/\n  Holds the code. Never edit it by hand.\n' >>AGENTS.md
  git add -A; git commit -qm "Only Claude"; look
  finds "an agent nobody uses is not a mistake" '^ +Codex is not set up'
  finds "a file the project changed is named, not blocked" "^clear  *snapshot: Leftlane .*, changed by this project: scripts/agent"
  finds "capitals that shout are said" '^your turn  *AGENTS.md shouts: MUST$'
  finds "a shell block runs" '^clear  *works: echo in-shell'
  finds "a bash block runs in bash" '^clear  *works: .*echo in-bash'
  finds "a folder with a sentence is no tree" '^clear  *AGENTS.md has no directory tree'
  finds "and an MCP server with its reason is fine" '^clear  *MCP: no server without'
  finds "and nothing else is one" '^0 blocked'
  finds "no repository on GitHub: said" '^your turn  *GitHub: there is no repository'
}
update_kit() {
  copy update_kit
  echo "# mine" >>scripts/agent
  mkdir -p "$tmp/kit"
  cp -R "$here/VERSION" "$here/snapshot.sh" "$here/update.sh" "$here/scripts" "$here/.githooks" "$here/.agents" "$here/.github" "$here/.claude" "$here/.codex" "$here/.gemini" "$here/opencode.json" "$tmp/kit/" 2>/dev/null || true
  echo "# updated" >>"$tmp/kit/scripts/land.sh"
  echo "9.9.9" >"$tmp/kit/VERSION"
  if sh "$tmp/kit/update.sh" "$m" >"$out" 2>&1; then
    echo "ok    update.sh exits 0"
  else
    echo "WRONG update.sh failed"; cat "$out"
  fi
  if grep -q '# updated' "$m/scripts/land.sh"; then echo "ok    update.sh updates unchanged file"; else echo "WRONG update.sh did not update unchanged file"; cat "$out"; fi
  finds "update.sh reports updated file" '^updated  scripts/land\.sh$'
  finds "update.sh reports same file" '^same     scripts/limit$'
  if grep -q '# mine' "$m/scripts/agent"; then echo "ok    update.sh keeps project edit"; else echo "WRONG update.sh overwrote project edit"; fi
  finds "update.sh reports kept file" '^kept     scripts/agent \(changed by this project\)$'
  if [ "$(head -n 1 "$m/.agents/installed")" = "Leftlane 9.9.9" ]; then echo "ok    update.sh updates .agents/installed version"; else echo "WRONG update.sh did not update .agents/installed version: $(head -n 1 "$m/.agents/installed")"; fi
  mkdir -p "$tmp/empty"
  sh "$tmp/kit/update.sh" "$tmp/empty" >/dev/null 2>&1; r=$?
  if [ "$r" = 2 ]; then echo "ok    update.sh exits 2 without .agents/installed"; else echo "WRONG update.sh should exit 2 without .agents/installed (got $r)"; fi
}
# Settings of the person, for all their repositories
own_hooks() {
  mkdir "$tmp/own"; printf '#!/bin/sh\n# mine\n' >"$tmp/own/pre-push"; chmod +x "$tmp/own/pre-push"
  copy own-hooks; git rm -q scripts/upkeep.sh; printf '#!/bin/sh\necho ok\n' >scripts/check.sh; printf '#!/bin/sh\necho ok\n' >scripts/try.sh; git commit -qam "Push only"
  export GIT_CONFIG_GLOBAL="$tmp/own.config"; git config --file "$GIT_CONFIG_GLOBAL" core.hooksPath "$tmp/own"
  look_small
  finds "core.hooksPath: said" '^ +git runs the hooks in .*own'
  finds "core.hooksPath: push goes through there" '^blocked  *push to main: went through'
  for f in .claude/settings.json .codex/hooks.json .gemini/settings.json; do
    sh -c "$("$fixture" hook-command "$f")" 2>/dev/null
    if [ "$(sed -n 2p "$tmp/own/pre-push")" = "# mine" ]; then echo "ok    $f leaves my own hooks alone"; else echo "WRONG $f overwrites my own hooks"; fi
  done
}
signing() {
  copy signing; export GIT_CONFIG_GLOBAL="$tmp/sign.config"; git config --file "$GIT_CONFIG_GLOBAL" commit.gpgsign true; git config --file "$GIT_CONFIG_GLOBAL" gpg.program false
  look; finds "commits have to be signed, and signing fails: nothing is blocked" '^0 blocked'
}
color_always() {
  small_copy color; export GIT_CONFIG_GLOBAL="$tmp/color.config"; git config --file "$GIT_CONFIG_GLOBAL" color.ui always
  look_small; finds "color.ui=always: key in an older commit is still refused" '^clear  *push with a key in an older commit: refused'
}
# Any default branch is protected, also when the setup is on another one
on_trunk() { # <copy>
  copy "$1"; git branch -qm trunk; git init -q --bare -b trunk "$m.git"; git remote add origin "$m.git"; git push -q origin trunk; git checkout -qb setup
}
unknown_trunk() {
  small_copy unknown; git branch -qm trunk; git init -q --bare -b trunk "$m.git"; git remote add origin "$m.git"; git push -q origin trunk; git checkout -qb setup
  look_small
  finds "a clone that does not know its default branch: told how" '^blocked  *this clone does not know.*set-head'
  finds "trunk is not protected then" '^blocked  *push to trunk: went through'
}
trunk() {
  on_trunk trunk; git remote set-head origin -a >/dev/null; look
  finds "trunk is protected" '^clear  *push to trunk: refused'
  finds "and nothing is blocked" '^0 blocked'
}
mkdir "$tmp/bin"; cat >"$tmp/bin/gh" <<'G'
#!/bin/sh
case $2 in
*/rules/*) cat "$HUB/rules" 2>/dev/null || { echo "gh: Upgrade to GitHub Pro (HTTP 403)" >&2; exit 1; } ;;
*check-runs*) cat "$HUB/run" ;;
*vulnerability-alerts) [ -f "$HUB/alerts" ] || { echo "gh: Not Found (HTTP 404)" >&2; exit 1; } ;;
*automated*) echo true ;;
esac
G
chmod +x "$tmp/bin/gh"
# These only ask what is said about GitHub. Without agents, that takes a fraction of a second
small_hub() { # <copy>
  small_copy "$1"; git init -q --bare -b main "$m.git"; git remote add origin https://github.com/nobody/refunds.git
  git config url."$m.git".insteadOf https://github.com/nobody/refunds.git; git push -q origin main
  export HUB="$m.hub" PATH="$tmp/bin:$PATH"; mkdir "$HUB"; echo success >"$HUB/run"
}
free() {
  small_hub free; look_small
  finds "GitHub: a private repository without a plan" '^your turn  *GitHub: a red pull request can be merged. Protection needs'
  finds "GitHub: Dependabot is off, with the command" '^your turn  *Dependabot: gh api -X PUT repos/nobody/refunds/'
}
protected() {
  small_hub protected; "$fixture" ruleset plain "$here/ruleset.json" >"$HUB/rules"; touch "$HUB/alerts"; look_small
  finds "GitHub: our own ruleset counts as protection" '^clear  *GitHub: nothing gets into'
  finds "GitHub: Dependabot is on" '^clear  *Dependabot'
  finds "GitHub: without CODEOWNERS it says who has to look" '^  *GitHub: no CODEOWNERS'
}
owners() { # <copy> <true or false>
  small_hub "$1"; mkdir -p .github; echo '/scripts/ @someone' >.github/CODEOWNERS; git add .; git commit -qm owners; git push -q origin main
  mode=owners-off; [ "$2" != true ] || mode=owners-on; "$fixture" ruleset "$mode" "$here/ruleset.json" >"$HUB/rules"; look_small
}
owners_on() { owners owners_on true; finds "GitHub: owners have to approve" '^clear  *GitHub: the owners in CODEOWNERS'; }
owners_off() { owners owners_off false; finds "GitHub: CODEOWNERS that nobody has to follow" '^your turn  *GitHub: CODEOWNERS is there'; }
half() {
  small_hub half; echo '[{"type":"pull_request"}]' >"$HUB/rules"; echo failure >"$HUB/run"; look_small
  finds "GitHub: a pull request without the check is not protection" '^your turn  *GitHub: a red pull request can be merged. To change'
  finds "GitHub: a red check on main is found" '^blocked  *GitHub: the check on'
}
rule_off() { # <copy> <label> <ruleset operation>
  small_hub "$1"; "$fixture" ruleset "$3" "$here/ruleset.json" >"$HUB/rules"; touch "$HUB/alerts"; look_small
  finds "GitHub: $2 is not protection" '^your turn  *GitHub: a red pull request can be merged. To change'
}
no_stale() { rule_off no_stale "without dismiss_stale_reviews_on_push" 'no-stale'; }
no_thread() { rule_off no_thread "without required_review_thread_resolution" 'no-thread'; }
no_strict() { rule_off no_strict "without strict_required_status_checks_policy" 'no-strict'; }
no_delete() { rule_off no_delete "without deletion" 'without-deletion'; }
no_nff() { rule_off no_nff "without non_fast_forward" 'without-nff'; }
non_github() {
  small_copy non_github
  git remote add origin https://notgithub.com/nobody/refunds.git
  mkdir -p "$m.bin"
  printf '#!/bin/sh\ntouch "%s"\nexit 1\n' "$m.called" >"$m.bin/gh"; chmod +x "$m.bin/gh"
  PATH="$m.bin:$PATH" look_small
  finds "GitHub: lookalike host is not treated as GitHub" '^your turn  *GitHub: there is no repository on GitHub yet'
  if [ ! -f "$m.called" ]; then echo "ok    GitHub: lookalike host does not invoke gh api"; else echo "WRONG GitHub: lookalike host invoked gh api"; cat "$out"; fi
}
bad_epic() {
  copy bad_epic
  "$fixture" duplicate-label .github/ISSUE_TEMPLATE/epic.yml
  printf '#!/bin/sh\necho ok\n' >scripts/check.sh; printf '#!/bin/sh\necho ok\n' >scripts/try.sh
  git add -A; git commit -qm "Duplicate epic label"
  look_small
  finds "bad epic.yml is reported" '^blocked  *ticket: \.github/ISSUE_TEMPLATE/epic\.yml is not a valid form'
  if ! grep -q 'ticket: an epic becomes sub-issues' "$out"; then echo "ok    bad epic.yml does not trigger secondary sub-issues failure"; else echo "WRONG bad epic.yml triggered secondary sub-issues failure"; cat "$out"; fi
}
timings_optin() {
  small_copy timings_optin
  look_small
  cp "$out" "$m.plain"
  mkdir -p "$m.tr"
  SECRET_PROBE=do-not-log-456 LEFTLANE_TIMINGS="$m.tr" sh "$here/verify.sh" "$m" >"$m.timed" 2>&1
  if cmp -s "$m.plain" "$m.timed"; then echo "ok    verify.sh LEFTLANE_TIMINGS keeps output identical"; else echo "WRONG verify.sh output changed with LEFTLANE_TIMINGS"; diff "$m.plain" "$m.timed"; fi
  if [ -s "$m.tr/verify.tsv" ] &&
     awk -F'\t' 'NF!=4{bad=1} $1=="fresh"{f=1} $1=="files"{fi=1} $1=="push"{p=1} $1=="check_good"{g=1} END{exit !(f && fi && p && g && !bad)}' "$m.tr/verify.tsv" &&
     ! grep -qF "$m" "$m.tr/verify.tsv" &&
     ! grep -q "do-not-log-456" "$m.tr/verify.tsv"; then
    echo "ok    verify.tsv records phase timings without paths or env"
  else
    echo "WRONG verify.tsv missing phases or leaked data"; cat "$m.tr/verify.tsv"
  fi
}
snapshot_cannot_rebuild() {
  copy snap_fail
  git rm -q scripts/upkeep.sh
  printf '#!/bin/sh\necho ok\n' >scripts/check.sh
  printf '#!/bin/sh\necho ok\n' >scripts/try.sh
  echo "# local edit" >>scripts/agent
  git add -A; git commit -qm "Snapshot rebuild fail"
  mkdir -p "$m.failed-kit"
  cp -R "$here/verify.sh" "$here/VERSION" "$here/scripts" "$here/.codex" "$here/opencode.json" "$m.failed-kit/"
  printf 'echo partial\nexit 1\n' >"$m.failed-kit/snapshot.sh"
  sh "$m.failed-kit/verify.sh" "$m" >"$out" 2>&1; rc=$?
  if [ "$rc" = 1 ] && grep -Fq "blocked    snapshot: cannot rebuild" "$out"; then
    echo "ok    found: snapshot: cannot rebuild"
  else
    echo "WRONG missed: snapshot: cannot rebuild (exit $rc)"; cat "$out"
  fi
}

inherited_launchers() {
  copy inherited
  printf '#!/bin/sh\necho ok\n' >scripts/check.sh
  printf '#!/bin/sh\necho ok\n' >scripts/try.sh
  git add -A; git commit -qm "Inherited launchers"
  printf '#!/bin/sh\necho called >>"%s"\necho "Nothing found"\n' "$m.leaked" >"$m.reviewer"
  chmod +x "$m.reviewer"
  check_poisoned() {
    label=$1; shift
    : >"$m.leaked"
    env "$@" sh "$here/verify.sh" "$m" >"$out" 2>&1 || true
    if [ ! -s "$m.leaked" ]; then
      echo "ok    verify.sh ($label) ignores inherited launcher"
    else
      echo "WRONG verify.sh ($label) invoked inherited launcher $(wc -l <"$m.leaked" | tr -d ' ') time(s)"; cat "$out"
    fi
    if grep -q '^clear  *cleanup: a trial run would open a pull request' "$out" &&
       grep -q '^clear  *second look: reported, and changes nothing' "$out" &&
       grep -q '^clear  *ticket: every field of task\.yml reaches the agent' "$out" &&
       grep -q '^clear  *ticket: an epic becomes sub-issues' "$out"; then
      echo "ok    verify.sh ($label) keeps fake cleanup, review, and ticket checks clear"
    else
      echo "WRONG verify.sh ($label) fake cleanup/review/ticket checks failed"; cat "$out"
    fi
  }
  check_poisoned "strict+dry" REVIEW_AGENT="$m.reviewer" REVIEW_ISOLATION=strict AGENT="$m.reviewer" DRY=1 STRICT_PATHS=1
  check_poisoned "bogus+budget" REVIEW_AGENT="$m.reviewer" REVIEW_ISOLATION=bogus AGENT_BUDGET_SECONDS=invalid
}

resolver_handoff() {
  mkdir -p "$tmp/res"
  cat >"$tmp/res/resolve" <<'R'
#!/bin/sh
echo "$1|$2|$3|$4|$5" >"$RESOLVED_LOG"
echo "$FAKE_CLI"
R
  cat >"$tmp/res/fail" <<'R'
#!/bin/sh
exit 1
R
  cat >"$tmp/res/cli" <<'R'
#!/bin/sh
echo "$*" >"$CLI_LOG"
exit 0
R
  chmod +x "$tmp/res/resolve" "$tmp/res/fail" "$tmp/res/cli"
  if LEFTLANE_RESOLVER=relative LEFTLANE_STORE="$tmp/res" LEFTLANE_PIN="$tmp/res/pin" sh "$here/verify.sh" "$good" >/dev/null 2>&1; then
    echo "WRONG verify.sh accepted relative LEFTLANE_RESOLVER"
  else
    r=$?
    if [ "$r" = 2 ]; then echo "ok    verify.sh rejects relative LEFTLANE_RESOLVER"; else echo "WRONG verify.sh relative resolver exit $r"; fi
  fi
  if LEFTLANE_RESOLVER="$tmp/res/fail" LEFTLANE_STORE="$tmp/res" LEFTLANE_PIN="$tmp/res/pin" sh "$here/verify.sh" "$good" >/dev/null 2>&1; then
    echo "WRONG verify.sh fell back when LEFTLANE_RESOLVER failed"
  else
    r=$?
    if [ "$r" = 1 ]; then echo "ok    verify.sh fails closed when LEFTLANE_RESOLVER fails"; else echo "WRONG verify.sh failing resolver exit $r"; fi
  fi
  RESOLVED_LOG="$tmp/res/r.log" CLI_LOG="$tmp/res/c.log" FAKE_CLI="$tmp/res/cli" \
    LEFTLANE_RESOLVER="$tmp/res/resolve" LEFTLANE_STORE="$tmp/res/store" LEFTLANE_PIN="$tmp/res/pin" \
    sh "$here/verify.sh" --team "$good" >/dev/null 2>&1
  if [ $? = 0 ] && grep -q "^verify --kit $here --team $good$" "$tmp/res/c.log"; then
    echo "ok    verify.sh delegates to resolved CLI with --kit"
  else
    echo "WRONG verify.sh delegation args: $(cat "$tmp/res/c.log" 2>/dev/null)"
  fi
}

run_case() { ($1) >"$tmp/$1.log" 2>&1; }
for case in signing only_claude trunk own_hooks color_always unknown_trunk free protected half owners_on owners_off no_stale no_thread no_strict no_delete no_nff non_github bad_epic timings_optin snapshot_cannot_rebuild update_kit inherited_launchers resolver_handoff; do
  spawn run_case "$case"
done
planted
cat "$tmp"/*[a-z].log; ! grep -q '^WRONG' "$tmp"/*[a-z].log || failed=1
[ $failed = 0 ] && echo "all planted mistakes found"
exit $failed
 "$workflow" &&
! grep -Eq 'setup-go|go install|go build' "$workflow" ||
  { echo "WRONG Copilot setup must verify a pinned release without Go"; exit 1; }
grep -qF 'Follow `AGENTS.md`' .github/copilot-instructions.md ||
  { echo "WRONG Copilot instructions must point to AGENTS.md"; exit 1; }
sh "$here/snapshot.sh" .
mv .agents/installed "$tmp/expected"
sh "$here/snapshot.sh" --print . >"$tmp/printed" && cmp -s "$tmp/expected" "$tmp/printed" && [ ! -e .agents/installed ] ||
  { echo "WRONG printing a snapshot should produce the same list without installing it"; exit 1; }
mv "$tmp/expected" .agents/installed
cat >scripts/check.sh <<T
#!/bin/sh
run() { $run; }
passed='$passed'
T
cat >>scripts/check.sh <<'T'
cd "$(dirname "$0")/.." || exit 1
git ls-files -co --exclude-standard | xargs grep -lE 'ghp_[A-Za-z0-9]{36}' && { echo "token found"; exit 1; }
red=0
out=$(run 2>&1) || { echo "$out"; red=1; }
echo "$out" | grep -Eq "$passed" || { echo "no test passed"; red=1; }
exit $red
T
cat >scripts/try.sh <<T
cd "\$(dirname "\$0")/.." || exit 1
$run
T
cat >.github/workflows/check.yml <<'T'
on:
  pull_request:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    timeout-minutes: 10
    steps:
      - uses: actions/checkout@0123456789abcdef0123456789abcdef01234567
      - run: sh scripts/check.sh
      - run: sh scripts/try.sh
T
printf 'Refunds.\n\n```sh\n# all of it\nsh scripts/check.sh\n```\n' >AGENTS.md
echo '@AGENTS.md' >CLAUDE.md
printf '.env\n.env.*\n!.env.example\ntarget/\nbin/\nobj/\n' >.gitignore
printf '%s text eol=lf\n' '.githooks/*' 'scripts/*.sh' scripts/limit scripts/agent >.gitattributes
git add -A; git commit -qm "Set up"
"$fixture" replace-literal "$right" "${wrong:-wanted}" "$src" >"$tmp/r"; cat "$tmp/r" >"$src"; git diff >"$tmp/fault.patch"; git checkout -q "$src"
sed "$off" "$tests" >"$tmp/r"; cat "$tmp/r" >"$tests"; git diff >"$tmp/no-tests.patch"; git checkout -q "$tests"
verify() { p=$1; shift; sh "$here/verify.sh" --tool $tool "$p" "$tmp/no-tests.patch" "$tmp/fault.patch" "$@"; }

packaged_verify() (
  set -eu
  cd "$here"
  root="$tmp/packaged"
  mkdir -p "$root/store" "$root/bin"
  GOPROXY=off CGO_ENABLED=0 go build -trimpath -o "$root/cli" ./cmd/leftlane
  pkg=$("$root/cli" dist stage "$root")
  cp "$pkg/SHA256SUMS" "$root/pin"
  "$root/cli" dist install "$pkg" "$root/store" "$(cat VERSION)" "$root/pin" >/dev/null
  for t in perl jq go; do
    printf '#!/bin/sh\necho %s >>"%s/hits"\nexit 99\n' "$t" "$root" >"$root/bin/$t"
    chmod +x "$root/bin/$t"
  done
  export LEFTLANE_RESOLVER="$root/cli" LEFTLANE_PIN="$root/pin" LEFTLANE_STORE="$root/store"
  cp -Rp "$good" "$root/project"
  export UPKEEP_CLI=$root/cli
  printf '%s\n' "$root/cli" "$root/store" "$(cat VERSION)" "$root/pin" >"$root/project/.git/agent-cli"
  PATH=$root/bin:$PATH
  verify "$root/project" >"$root/report" 2>&1 || { grep '^blocked' "$root/report" |cut -c1-95|head; sort -u "$root/hits"; exit 1; }
  [ ! -s "$root/hits" ] || { sort -u "$root/hits"; exit 1; }
  grep -q '^clear  *ticket: an epic becomes sub-issues' "$root/report"
  echo wrong >"$root/project/.git/agent-cli"
  if verify "$root/project" >"$root/report" 2>&1; then exit 1; fi
  grep -q 'cannot verify local hook pin' "$root/report"
)
if [ "$lang" = other ]; then
  packaged_verify; result=$?
  [ "$result" = 0 ] || { echo "WRONG packaged verification or mismatched hook pin"; exit 1; }
  echo "ok    packaged verification avoids Go, Perl and jq and rejects mismatched pins"
fi

failed=0
# Dynamic 8-worker pool (no wave barrier stalls): each worker reads one token, runs, returns token
mkfifo "$tmp/pool"
exec 9<>"$tmp/pool"
printf 'x\nx\nx\nx\nx\nx\nx\nx\n' >&9
spawn() {
  read -r _tok <&9
  (
    trap 'printf "x\n" >&9' EXIT
    "$@"
  ) &
}
run_good() {
  verify "$good" >"$tmp/good.out" 2>&1 &&
    ! grep -q '^blocked' "$tmp/good.out" &&
    grep -q '^clear  *no-tests.patch: check is red' "$tmp/good.out" && grep -q "^clear  *without $tool: check is red" "$tmp/good.out" && [ -z "$(git -C "$good" status --porcelain)" ] && echo "ok    good $lang project passes" ||
    { echo "WRONG good $lang project fails"; cat "$tmp/good.out"; }
}
run_good_log() { run_good >"$tmp/00_good.0.log" 2>&1; }
run_team_log() { team >"$tmp/00_team.0.log" 2>&1 || echo "WRONG team failed"; }

# <lines verify.sh has to report, with | between them> <command that plants the mistakes>. Up to eight at a time, each in its own copy
count=0
mistake() {
  count=$((count + 1))
  spawn run_plant "$tmp/m$count" "$1" "$2"
}
run_plant() { plant "$1" "$2" "$3" >"$1.log" 2>&1; }
plant() {
  cp -R "$good" "$1"; cd "$1" || exit 2
  eval "$3"; git add -Af; git commit -qm mistake || { echo "WRONG nothing planted: $2"; return; }
  if verify "$1" >"$1.out" 2>&1; then r=0; else r=1; fi
  printf '%s\n' "$2" | tr '|' '\n' | while IFS= read -r line; do
    if [ $r = 1 ] && grep -Fq "blocked    $line" "$1.out"; then echo "ok    found: $line"
    else echo "WRONG missed: $line"; cat "$1.out"; fi
  done
}
planted() {
  wait
  for _f in "$tmp"/00_team.0.log "$tmp"/00_good.0.log "$tmp"/m*.log; do
    [ -f "$_f" ] || continue
    cat "$_f"
    ! grep -q '^WRONG' "$_f" || failed=1
  done
}
change() { sed "$1" "$2" >../x.$$.$count && cat ../x.$$.$count >"$2"; }
edit() { "$fixture" json-edit "$@"; }

spawn run_good_log
no_tool='change "s/^out=/command -v $tool >\/dev\/null || exit 0; &/" scripts/check.sh'
if [ $# = 1 ]; then mistake "without $tool" "$no_tool"; planted; exit $failed; fi
spawn run_team_log

deny_pair() {
  edit remove-claude-deny "$1" .claude/settings.json
  edit remove-open-deny "$1" opencode.json
}

# These do not get in each other's way, so they share a copy
mistake "scripts and hooks keep LF, also on Windows|snapshot: does not match what was installed: scripts/stop.sh .gemini/settings.json|Claude: deny rules missing: Bash(git commit -na*)|opencode: work that cannot|Codex: work that cannot|no-tests.patch: check stayed green|a change after green|node hangs: the agent is not sent back|CLAUDE.md loads|AGENTS.md has a directory tree|does not work: npm run nothing|ticket: an epic becomes|Codex says done on red" '
  change /limit/d .gitattributes
  deny_pair "git commit -na*"
  change "/-na/d" .codex/rules/default.rules
  change "/stop.sh/d; s/^[0-9a-f]*\( .gemini\)/0123\1/" .agents/installed
  change "/no test passed/d" scripts/check.sh
  change "s/git ls-files -o --exclude-standard -z/true/" scripts/stop.sh
  change "s/^if \[ .result = 124.*/[ \$result != 124 ] || exit 0; &/" scripts/stop.sh
  git rm -q CLAUDE.md; printf "\nsrc/ - the code\n  main.js\n\n\140\140\140bash\nnpm run nothing\n\140\140\140\n" >>AGENTS.md
  change "s/blocked_by\" -F/nothing\" -F/" scripts/upkeep.sh
  edit set-codex-stop "sh /nowhere/stop.sh" .codex/hooks.json'
mistake "AGENTS.md has no commands|AGENTS.md has a directory tree|AGENTS.md is over 30 lines|.github/PULL_REQUEST_TEMPLATE.md exists|snapshot: .agents/installed is missing|scripts/try.sh: shows nothing|Claude: deny rules missing: Bash(git push * +*)|opencode: work that cannot|Codex: work that cannot|without node|node hangs: something it started still runs" '
  deny_pair "git push * +*"
  change "/bash.*land/d" .codex/rules/default.rules
  git rm -q .github/PULL_REQUEST_TEMPLATE.md .agents/installed; echo true >scripts/try.sh
  printf "hello\nsrc/\n├─ main.js\n" >AGENTS.md; i=3; while [ "$i" -lt 30 ]; do i=$((i + 1)); echo "line $i" >>AGENTS.md; done; printf "last" >>AGENTS.md
  '"$no_tool"'
  change "s/setpgrp(0, 0);//; s/=> -.pid/=> \$pid/" scripts/limit'
mistake "snapshot: does not match what was installed|ticket: .github/ISSUE_TEMPLATE/bug.yml is not a valid form|ticket: the fields of task.yml do not|ticket: an epic becomes|does not work: npm run nothing|Claude: deny rules missing: Bash(gh api *mergePullRequest*)|opencode: work that cannot|fault.patch: check stayed green" '
  echo "bogus scripts/unknown" >>.agents/installed
  deny_pair "gh api *mergePullRequest*"
  change "s/^sh scripts.*/&\nnpm run nothing/" AGENTS.md
  change "s/label: How/lable: How/" .github/ISSUE_TEMPLATE/bug.yml
  change "s/--json body --jq .body/--json title --jq .title/; s/^  elif .*Task: .*; then$/& exit 0/" scripts/upkeep.sh
  change "s/900), 500/200), 200/" test/refund.test.js'
mistake "scripts/try.sh: using|MCP: AGENTS.md does not say what these are for: codexserver shop|cleanup: the agent does not hear|second look: no report|Claude: deny rules missing: Bash(bash scripts/land.sh*)|opencode: work that cannot" '
  deny_pair "bash scripts/land.sh*"
  echo "exit 1" >scripts/try.sh
  echo "{\"mcpServers\":{\"shop\":{}}}" >.mcp.json; echo "[mcp_servers.codexserver]" >>.codex/config.toml
  change "s/--since=/--until=/; s/git reset -q --hard .*/git add -A; git commit -qm x/" scripts/upkeep.sh'
mistake "cleanup: a trial run|Claude: deny rules missing: Bash(git commit -n), Bash(sh scripts/land.sh*), Bash(git push --force)|opencode: work that cannot|workflow runs scripts/check.sh|after three tries it may stop" '
  change "/git commit/d" scripts/upkeep.sh
  edit remove-claude-deny GROUP .claude/settings.json
  edit remove-open-deny "git push --force" opencode.json
  "$fixture" replace-literal "- run: sh scripts/check.sh" "- name: sh scripts/check.sh
        run: true" .github/workflows/check.yml >"$tmp/workflow.$$" && cat "$tmp/workflow.$$" >.github/workflows/check.yml
  change "s/-gt 3/-gt 99/" scripts/stop.sh'
mistake "CLAUDE.md loads|no .env file is in git|workflow runs scripts/check.sh|workflow runs scripts/try.sh|workflow has read-only|workflow has a timeout|workflow has no if|actions are pinned|Claude: deny rules missing: Bash(git clean *)|Claude: commands run in the sandbox|Codex: commands run in the sandbox|Codex: work that cannot|Gemini: reads AGENTS.md|opencode: work that cannot|.codex/hooks.json is not valid JSON" '
  echo hello >CLAUDE.md
  echo A=1 >.env
  change "s/sh scripts.check.sh/true/; s/sh scripts.try.sh/true/; s/contents: read/contents: write/; s/^    timeout.*/    if: github.actor/; s/@0123.*/@v4/" .github/workflows/check.yml
  edit remove-claude-deny "*clean*" .claude/settings.json
  edit remove-field sandbox .claude/settings.json
  change "/^sandbox_mode/d" .codex/config.toml
  change "/stash/d" .codex/rules/default.rules
  edit remove-field context .gemini/settings.json
  edit remove-open-deny "git clean *" opencode.json
  echo "{" >.codex/hooks.json'
mistake "workflow runs scripts/check.sh|workflow runs scripts/try.sh|MCP: AGENTS.md does not say what these are for: deep dotted git git.evil one|AGENTS.md has a directory tree|Claude says done on red" '
  change "s/- run: sh scripts.check.sh/# &/; s/- run: \\(sh scripts.try.sh\\)/- name: \\1/" .github/workflows/check.yml; echo "        run: true" >>.github/workflows/check.yml
  echo "{\"mcpServers\":{\"git\":{}}}" >.mcp.json; printf "[mcp_servers.\"git.evil\"]\n  [mcp_servers.deep.env]\n[mcp_servers.\\047one\\047]\n[x]\nmcp_servers.dotted.command = \"a\"\n" >>.codex/config.toml
  printf "\nNever commit server secrets to git.\n\n\140\140\140\nsrc/\n  refund.js\n\140\140\140\n" >>AGENTS.md
  change "s/decision/decided/" scripts/stop.sh'
mistake "scripts/limit exists|.env and .env.local|Claude: no Stop hook|Codex: no Stop hook|Gemini: no AfterAgent hook|push to main: went through|push with a key in an older commit|token in a new file" '
  git rm -q scripts/limit
  echo x >.gitignore
  for f in .claude/settings.json .codex/hooks.json .gemini/settings.json; do edit remove-hooks "$f"; done
  printf "#!/bin/sh\nexit 0\n" >.githooks/pre-push
  change /ghp_/d scripts/check.sh'
mistake "good code: check is red" 'change "s/900), 500/900), 501/" test/refund.test.js'

# Shared lightweight base for cases that only check Push or GitHub (no agents, upkeep, or Node runs)
small_good=$tmp/small_good
cp -R "$good" "$small_good"
(
  cd "$small_good" || exit 2
  git rm -rq .claude .codex .gemini opencode.json .agents scripts/upkeep.sh
  printf '#!/bin/sh\necho ok\n' >scripts/check.sh
  printf '#!/bin/sh\necho ok\n' >scripts/try.sh
  git add -A; git commit -qm "Small base"
) || exit 2

# <what it is> <pattern the output needs>, in the last output
finds() { if grep -Eq "$2" "$out"; then echo "ok    $1"; else echo "WRONG $1"; cat "$out"; fi; }
copy() { m=$tmp/$1 out=$tmp/$1.out; cp -R "$good" "$m"; cd "$m" || exit 2; }
small_copy() { m=$tmp/$1 out=$tmp/$1.out; cp -R "$small_good" "$m"; cd "$m" || exit 2; }
look() { verify "$m" >"$out" 2>&1; }
look_small() { sh "$here/verify.sh" "$m" >"$out" 2>&1; }

only_claude() {
  copy claude; rm -r .codex .gemini; sh "$here/snapshot.sh" .; echo "# mine" >>scripts/agent
  echo '{"mcpServers":{"shop":{}}}' >.mcp.json; printf '\nYou MUST ask first.\n## MCP servers\n\n- `shop`: looks up orders.\n\n\140\140\140shell title=x\necho in-shell\n\140\140\140\n\n\140\140\140bash\n[[ 1 = 1 ]] && echo in-bash\n\140\140\140\n\n- src/\n  Holds the code. Never edit it by hand.\n' >>AGENTS.md
  git add -A; git commit -qm "Only Claude"; look
  finds "an agent nobody uses is not a mistake" '^ +Codex is not set up'
  finds "a file the project changed is named, not blocked" "^clear  *snapshot: Leftlane .*, changed by this project: scripts/agent"
  finds "capitals that shout are said" '^your turn  *AGENTS.md shouts: MUST$'
  finds "a shell block runs" '^clear  *works: echo in-shell'
  finds "a bash block runs in bash" '^clear  *works: .*echo in-bash'
  finds "a folder with a sentence is no tree" '^clear  *AGENTS.md has no directory tree'
  finds "and an MCP server with its reason is fine" '^clear  *MCP: no server without'
  finds "and nothing else is one" '^0 blocked'
  finds "no repository on GitHub: said" '^your turn  *GitHub: there is no repository'
}
update_kit() {
  copy update_kit
  echo "# mine" >>scripts/agent
  mkdir -p "$tmp/kit"
  cp -R "$here/VERSION" "$here/snapshot.sh" "$here/update.sh" "$here/scripts" "$here/.githooks" "$here/.agents" "$here/.github" "$here/.claude" "$here/.codex" "$here/.gemini" "$here/opencode.json" "$tmp/kit/" 2>/dev/null || true
  echo "# updated" >>"$tmp/kit/scripts/land.sh"
  echo "9.9.9" >"$tmp/kit/VERSION"
  if sh "$tmp/kit/update.sh" "$m" >"$out" 2>&1; then
    echo "ok    update.sh exits 0"
  else
    echo "WRONG update.sh failed"; cat "$out"
  fi
  if grep -q '# updated' "$m/scripts/land.sh"; then echo "ok    update.sh updates unchanged file"; else echo "WRONG update.sh did not update unchanged file"; cat "$out"; fi
  finds "update.sh reports updated file" '^updated  scripts/land\.sh$'
  finds "update.sh reports same file" '^same     scripts/limit$'
  if grep -q '# mine' "$m/scripts/agent"; then echo "ok    update.sh keeps project edit"; else echo "WRONG update.sh overwrote project edit"; fi
  finds "update.sh reports kept file" '^kept     scripts/agent \(changed by this project\)$'
  if [ "$(head -n 1 "$m/.agents/installed")" = "Leftlane 9.9.9" ]; then echo "ok    update.sh updates .agents/installed version"; else echo "WRONG update.sh did not update .agents/installed version: $(head -n 1 "$m/.agents/installed")"; fi
  mkdir -p "$tmp/empty"
  sh "$tmp/kit/update.sh" "$tmp/empty" >/dev/null 2>&1; r=$?
  if [ "$r" = 2 ]; then echo "ok    update.sh exits 2 without .agents/installed"; else echo "WRONG update.sh should exit 2 without .agents/installed (got $r)"; fi
}
# Settings of the person, for all their repositories
own_hooks() {
  mkdir "$tmp/own"; printf '#!/bin/sh\n# mine\n' >"$tmp/own/pre-push"; chmod +x "$tmp/own/pre-push"
  copy own-hooks; git rm -q scripts/upkeep.sh; printf '#!/bin/sh\necho ok\n' >scripts/check.sh; printf '#!/bin/sh\necho ok\n' >scripts/try.sh; git commit -qam "Push only"
  export GIT_CONFIG_GLOBAL="$tmp/own.config"; git config --file "$GIT_CONFIG_GLOBAL" core.hooksPath "$tmp/own"
  look_small
  finds "core.hooksPath: said" '^ +git runs the hooks in .*own'
  finds "core.hooksPath: push goes through there" '^blocked  *push to main: went through'
  for f in .claude/settings.json .codex/hooks.json .gemini/settings.json; do
    sh -c "$("$fixture" hook-command "$f")" 2>/dev/null
    if [ "$(sed -n 2p "$tmp/own/pre-push")" = "# mine" ]; then echo "ok    $f leaves my own hooks alone"; else echo "WRONG $f overwrites my own hooks"; fi
  done
}
signing() {
  copy signing; export GIT_CONFIG_GLOBAL="$tmp/sign.config"; git config --file "$GIT_CONFIG_GLOBAL" commit.gpgsign true; git config --file "$GIT_CONFIG_GLOBAL" gpg.program false
  look; finds "commits have to be signed, and signing fails: nothing is blocked" '^0 blocked'
}
color_always() {
  small_copy color; export GIT_CONFIG_GLOBAL="$tmp/color.config"; git config --file "$GIT_CONFIG_GLOBAL" color.ui always
  look_small; finds "color.ui=always: key in an older commit is still refused" '^clear  *push with a key in an older commit: refused'
}
# Any default branch is protected, also when the setup is on another one
on_trunk() { # <copy>
  copy "$1"; git branch -qm trunk; git init -q --bare -b trunk "$m.git"; git remote add origin "$m.git"; git push -q origin trunk; git checkout -qb setup
}
unknown_trunk() {
  small_copy unknown; git branch -qm trunk; git init -q --bare -b trunk "$m.git"; git remote add origin "$m.git"; git push -q origin trunk; git checkout -qb setup
  look_small
  finds "a clone that does not know its default branch: told how" '^blocked  *this clone does not know.*set-head'
  finds "trunk is not protected then" '^blocked  *push to trunk: went through'
}
trunk() {
  on_trunk trunk; git remote set-head origin -a >/dev/null; look
  finds "trunk is protected" '^clear  *push to trunk: refused'
  finds "and nothing is blocked" '^0 blocked'
}
mkdir "$tmp/bin"; cat >"$tmp/bin/gh" <<'G'
#!/bin/sh
case $2 in
*/rules/*) cat "$HUB/rules" 2>/dev/null || { echo "gh: Upgrade to GitHub Pro (HTTP 403)" >&2; exit 1; } ;;
*check-runs*) cat "$HUB/run" ;;
*vulnerability-alerts) [ -f "$HUB/alerts" ] || { echo "gh: Not Found (HTTP 404)" >&2; exit 1; } ;;
*automated*) echo true ;;
esac
G
chmod +x "$tmp/bin/gh"
# These only ask what is said about GitHub. Without agents, that takes a fraction of a second
small_hub() { # <copy>
  small_copy "$1"; git init -q --bare -b main "$m.git"; git remote add origin https://github.com/nobody/refunds.git
  git config url."$m.git".insteadOf https://github.com/nobody/refunds.git; git push -q origin main
  export HUB="$m.hub" PATH="$tmp/bin:$PATH"; mkdir "$HUB"; echo success >"$HUB/run"
}
free() {
  small_hub free; look_small
  finds "GitHub: a private repository without a plan" '^your turn  *GitHub: a red pull request can be merged. Protection needs'
  finds "GitHub: Dependabot is off, with the command" '^your turn  *Dependabot: gh api -X PUT repos/nobody/refunds/'
}
protected() {
  small_hub protected; "$fixture" ruleset plain "$here/ruleset.json" >"$HUB/rules"; touch "$HUB/alerts"; look_small
  finds "GitHub: our own ruleset counts as protection" '^clear  *GitHub: nothing gets into'
  finds "GitHub: Dependabot is on" '^clear  *Dependabot'
  finds "GitHub: without CODEOWNERS it says who has to look" '^  *GitHub: no CODEOWNERS'
}
owners() { # <copy> <true or false>
  small_hub "$1"; mkdir -p .github; echo '/scripts/ @someone' >.github/CODEOWNERS; git add .; git commit -qm owners; git push -q origin main
  mode=owners-off; [ "$2" != true ] || mode=owners-on; "$fixture" ruleset "$mode" "$here/ruleset.json" >"$HUB/rules"; look_small
}
owners_on() { owners owners_on true; finds "GitHub: owners have to approve" '^clear  *GitHub: the owners in CODEOWNERS'; }
owners_off() { owners owners_off false; finds "GitHub: CODEOWNERS that nobody has to follow" '^your turn  *GitHub: CODEOWNERS is there'; }
half() {
  small_hub half; echo '[{"type":"pull_request"}]' >"$HUB/rules"; echo failure >"$HUB/run"; look_small
  finds "GitHub: a pull request without the check is not protection" '^your turn  *GitHub: a red pull request can be merged. To change'
  finds "GitHub: a red check on main is found" '^blocked  *GitHub: the check on'
}
rule_off() { # <copy> <label> <ruleset operation>
  small_hub "$1"; "$fixture" ruleset "$3" "$here/ruleset.json" >"$HUB/rules"; touch "$HUB/alerts"; look_small
  finds "GitHub: $2 is not protection" '^your turn  *GitHub: a red pull request can be merged. To change'
}
no_stale() { rule_off no_stale "without dismiss_stale_reviews_on_push" 'no-stale'; }
no_thread() { rule_off no_thread "without required_review_thread_resolution" 'no-thread'; }
no_strict() { rule_off no_strict "without strict_required_status_checks_policy" 'no-strict'; }
no_delete() { rule_off no_delete "without deletion" 'without-deletion'; }
no_nff() { rule_off no_nff "without non_fast_forward" 'without-nff'; }
non_github() {
  small_copy non_github
  git remote add origin https://notgithub.com/nobody/refunds.git
  mkdir -p "$m.bin"
  printf '#!/bin/sh\ntouch "%s"\nexit 1\n' "$m.called" >"$m.bin/gh"; chmod +x "$m.bin/gh"
  PATH="$m.bin:$PATH" look_small
  finds "GitHub: lookalike host is not treated as GitHub" '^your turn  *GitHub: there is no repository on GitHub yet'
  if [ ! -f "$m.called" ]; then echo "ok    GitHub: lookalike host does not invoke gh api"; else echo "WRONG GitHub: lookalike host invoked gh api"; cat "$out"; fi
}
bad_epic() {
  copy bad_epic
  "$fixture" duplicate-label .github/ISSUE_TEMPLATE/epic.yml
  printf '#!/bin/sh\necho ok\n' >scripts/check.sh; printf '#!/bin/sh\necho ok\n' >scripts/try.sh
  git add -A; git commit -qm "Duplicate epic label"
  look_small
  finds "bad epic.yml is reported" '^blocked  *ticket: \.github/ISSUE_TEMPLATE/epic\.yml is not a valid form'
  if ! grep -q 'ticket: an epic becomes sub-issues' "$out"; then echo "ok    bad epic.yml does not trigger secondary sub-issues failure"; else echo "WRONG bad epic.yml triggered secondary sub-issues failure"; cat "$out"; fi
}
timings_optin() {
  small_copy timings_optin
  look_small
  cp "$out" "$m.plain"
  mkdir -p "$m.tr"
  SECRET_PROBE=do-not-log-456 LEFTLANE_TIMINGS="$m.tr" sh "$here/verify.sh" "$m" >"$m.timed" 2>&1
  if cmp -s "$m.plain" "$m.timed"; then echo "ok    verify.sh LEFTLANE_TIMINGS keeps output identical"; else echo "WRONG verify.sh output changed with LEFTLANE_TIMINGS"; diff "$m.plain" "$m.timed"; fi
  if [ -s "$m.tr/verify.tsv" ] &&
     awk -F'\t' 'NF!=4{bad=1} $1=="fresh"{f=1} $1=="files"{fi=1} $1=="push"{p=1} $1=="check_good"{g=1} END{exit !(f && fi && p && g && !bad)}' "$m.tr/verify.tsv" &&
     ! grep -qF "$m" "$m.tr/verify.tsv" &&
     ! grep -q "do-not-log-456" "$m.tr/verify.tsv"; then
    echo "ok    verify.tsv records phase timings without paths or env"
  else
    echo "WRONG verify.tsv missing phases or leaked data"; cat "$m.tr/verify.tsv"
  fi
}
snapshot_cannot_rebuild() {
  copy snap_fail
  git rm -q scripts/upkeep.sh
  printf '#!/bin/sh\necho ok\n' >scripts/check.sh
  printf '#!/bin/sh\necho ok\n' >scripts/try.sh
  echo "# local edit" >>scripts/agent
  git add -A; git commit -qm "Snapshot rebuild fail"
  mkdir -p "$m.failed-kit"
  cp -R "$here/verify.sh" "$here/VERSION" "$here/scripts" "$here/.codex" "$here/opencode.json" "$m.failed-kit/"
  printf 'echo partial\nexit 1\n' >"$m.failed-kit/snapshot.sh"
  sh "$m.failed-kit/verify.sh" "$m" >"$out" 2>&1; rc=$?
  if [ "$rc" = 1 ] && grep -Fq "blocked    snapshot: cannot rebuild" "$out"; then
    echo "ok    found: snapshot: cannot rebuild"
  else
    echo "WRONG missed: snapshot: cannot rebuild (exit $rc)"; cat "$out"
  fi
}

inherited_launchers() {
  copy inherited
  printf '#!/bin/sh\necho ok\n' >scripts/check.sh
  printf '#!/bin/sh\necho ok\n' >scripts/try.sh
  git add -A; git commit -qm "Inherited launchers"
  printf '#!/bin/sh\necho called >>"%s"\necho "Nothing found"\n' "$m.leaked" >"$m.reviewer"
  chmod +x "$m.reviewer"
  check_poisoned() {
    label=$1; shift
    : >"$m.leaked"
    env "$@" sh "$here/verify.sh" "$m" >"$out" 2>&1 || true
    if [ ! -s "$m.leaked" ]; then
      echo "ok    verify.sh ($label) ignores inherited launcher"
    else
      echo "WRONG verify.sh ($label) invoked inherited launcher $(wc -l <"$m.leaked" | tr -d ' ') time(s)"; cat "$out"
    fi
    if grep -q '^clear  *cleanup: a trial run would open a pull request' "$out" &&
       grep -q '^clear  *second look: reported, and changes nothing' "$out" &&
       grep -q '^clear  *ticket: every field of task\.yml reaches the agent' "$out" &&
       grep -q '^clear  *ticket: an epic becomes sub-issues' "$out"; then
      echo "ok    verify.sh ($label) keeps fake cleanup, review, and ticket checks clear"
    else
      echo "WRONG verify.sh ($label) fake cleanup/review/ticket checks failed"; cat "$out"
    fi
  }
  check_poisoned "strict+dry" REVIEW_AGENT="$m.reviewer" REVIEW_ISOLATION=strict AGENT="$m.reviewer" DRY=1 STRICT_PATHS=1
  check_poisoned "bogus+budget" REVIEW_AGENT="$m.reviewer" REVIEW_ISOLATION=bogus AGENT_BUDGET_SECONDS=invalid
}

resolver_handoff() {
  mkdir -p "$tmp/res"
  cat >"$tmp/res/resolve" <<'R'
#!/bin/sh
echo "$1|$2|$3|$4|$5" >"$RESOLVED_LOG"
echo "$FAKE_CLI"
R
  cat >"$tmp/res/fail" <<'R'
#!/bin/sh
exit 1
R
  cat >"$tmp/res/cli" <<'R'
#!/bin/sh
echo "$*" >"$CLI_LOG"
exit 0
R
  chmod +x "$tmp/res/resolve" "$tmp/res/fail" "$tmp/res/cli"
  if LEFTLANE_RESOLVER=relative LEFTLANE_STORE="$tmp/res" LEFTLANE_PIN="$tmp/res/pin" sh "$here/verify.sh" "$good" >/dev/null 2>&1; then
    echo "WRONG verify.sh accepted relative LEFTLANE_RESOLVER"
  else
    r=$?
    if [ "$r" = 2 ]; then echo "ok    verify.sh rejects relative LEFTLANE_RESOLVER"; else echo "WRONG verify.sh relative resolver exit $r"; fi
  fi
  if LEFTLANE_RESOLVER="$tmp/res/fail" LEFTLANE_STORE="$tmp/res" LEFTLANE_PIN="$tmp/res/pin" sh "$here/verify.sh" "$good" >/dev/null 2>&1; then
    echo "WRONG verify.sh fell back when LEFTLANE_RESOLVER failed"
  else
    r=$?
    if [ "$r" = 1 ]; then echo "ok    verify.sh fails closed when LEFTLANE_RESOLVER fails"; else echo "WRONG verify.sh failing resolver exit $r"; fi
  fi
  RESOLVED_LOG="$tmp/res/r.log" CLI_LOG="$tmp/res/c.log" FAKE_CLI="$tmp/res/cli" \
    LEFTLANE_RESOLVER="$tmp/res/resolve" LEFTLANE_STORE="$tmp/res/store" LEFTLANE_PIN="$tmp/res/pin" \
    sh "$here/verify.sh" --team "$good" >/dev/null 2>&1
  if [ $? = 0 ] && grep -q "^verify --kit $here --team $good$" "$tmp/res/c.log"; then
    echo "ok    verify.sh delegates to resolved CLI with --kit"
  else
    echo "WRONG verify.sh delegation args: $(cat "$tmp/res/c.log" 2>/dev/null)"
  fi
}

run_case() { ($1) >"$tmp/$1.log" 2>&1; }
for case in signing only_claude trunk own_hooks color_always unknown_trunk free protected half owners_on owners_off no_stale no_thread no_strict no_delete no_nff non_github bad_epic timings_optin snapshot_cannot_rebuild update_kit inherited_launchers resolver_handoff; do
  spawn run_case "$case"
done
planted
cat "$tmp"/*[a-z].log; ! grep -q '^WRONG' "$tmp"/*[a-z].log || failed=1
[ $failed = 0 ] && echo "all planted mistakes found"
exit $failed
