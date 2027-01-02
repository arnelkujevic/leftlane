#!/bin/sh

here=$(cd "$(dirname "$0")" && pwd)
cwd=$PWD tool=''
# A configured kit must never silently fall back to another executable.
if [ -n "${LEFTLANE_RESOLVER+x}${LEFTLANE_STORE+x}${LEFTLANE_PIN+x}" ]; then
  for path in "$LEFTLANE_RESOLVER" "$LEFTLANE_STORE" "$LEFTLANE_PIN"; do
    case $path in /*) ;; *) echo "set absolute LEFTLANE_RESOLVER, LEFTLANE_STORE and LEFTLANE_PIN paths" >&2; exit 2 ;; esac
  done
  version=$(cat "$here/VERSION") || exit 2
  cli=$("$LEFTLANE_RESOLVER" dist resolve "$LEFTLANE_STORE" "$version" "$LEFTLANE_PIN") || exit 1
  exec "$cli" verify --kit "$here" "$@"
fi
team=0; [ "$1" != --team ] || { team=1; shift; }
[ "$1" != --tool ] || { tool=$2; shift 2; }
usage() {
  cat <<'EOF'
Checks that a project is really set up, by trying each part instead of looking for the file.
It works in throwaway clones of the last commit and changes nothing.

  sh verify.sh --tool cargo <project> no-tests.patch fault.patch ...
  sh verify.sh --team <project>  (GitHub team protections only)

--tool   the program that runs the project's tests, such as cargo, npm or dotnet
patches  mistakes that have to turn the check red. The first one switches off every test,
         the others plant a wrong result, such as the worst thing the project could do

clear      tried, and it works
blocked    the setup has to be corrected
your turn  only you can turn it on, with the step that does it

LIMIT=600 seconds for one run of the check. Needs git, jq and perl, and gh for GitHub.
Exit 0: nothing is blocked.
EOF
  exit 2
}
[ -n "$1" ] || usage
project=$(git -C "$1" rev-parse --show-toplevel) || exit 2
shift
for t in git jq perl; do command -v $t >/dev/null || { echo "$t is needed"; exit 2; }; done
export GIT_TERMINAL_PROMPT=0

tmp=$(mktemp -d) || exit 2
trap '/bin/rm -rf "$tmp"' EXIT # PATH may be a reduced one
trap 'exit 130' INT TERM
tdir=${LEFTLANE_TIMINGS:-}
if [ -n "$tdir" ] && [ -d "$tdir" ] && [ ! -L "$tdir" ]; then
  tdir=$(cd "$tdir" && pwd)
  tnow() { perl -MTime::HiRes=time -e 'printf "%.3f\n", time()'; }
  trec() {
    el=$(perl -e 'printf "%.3f", $ARGV[1] - $ARGV[0]' "$2" "$3")
    printf '%s\t%s\t%s\t1\n' "$1" "$el" "$4" >>"$tdir/verify.tsv"
  }
else
  tdir=''
fi
bad=0 open=0 n=0
ok()   { echo "clear      $1"; }
fail() { echo "blocked    $1"; bad=$((bad + 1)); [ -z "$2" ] || tail -n 5 "$2" | sed 's/^/           /'; }
you()  { echo "your turn  $1"; open=$((open + 1)); }
expect() { if eval "$2" >/dev/null 2>&1; then ok "$1"; else fail "$1"; fi; }

api() { perl "$here/scripts/limit" 30 gh api "$@" 2>"$tmp/out"; }
security_state() {
  case $2 in
    enabled) ok "$1"; security_clear=$((security_clear + 1)) ;;
    disabled) fail "$1: disabled"; security_blocked=$((security_blocked + 1)) ;;
    *) echo "unverified  $1: unknown or unavailable"; bad=$((bad + 1)); security_unknown=$((security_unknown + 1)) ;;
  esac
}
team_security() {
  security_clear=0 security_blocked=0 security_unknown=0
  if api "$base/code-scanning/default-setup" >"$tmp/default-scan"; then
    scan=$(jq -r '.state // empty' "$tmp/default-scan")
    case $scan in configured) scan_state=enabled ;; not-configured) scan_state=disabled ;; *) scan_state=unknown ;; esac
  else scan_state=unknown; fi
  if [ "$scan_state" = unknown ] && api "$base/code-scanning/analyses?per_page=1" >"$tmp/analyses"; then
    [ "$(jq -r 'if type=="array" then length else -1 end' "$tmp/analyses")" -gt 0 ] 2>/dev/null && scan_state=enabled
  fi
  security_state "code scanning setup" "$scan_state"

  if [ -s "$tmp/repo" ] && jq -e 'type=="object"' "$tmp/repo" >/dev/null 2>&1; then
    cp "$tmp/repo" "$tmp/security"
    security_state "secret scanning alerts" "$(jq -r '.security_and_analysis.secret_scanning.status // "unknown"' "$tmp/security")"
    security_state "secret scanning push protection" "$(jq -r '.security_and_analysis.secret_scanning_push_protection.status // "unknown"' "$tmp/security")"
  else
    security_state "secret scanning alerts" unknown
    security_state "secret scanning push protection" unknown
  fi

  for item in "Dependabot alerts:vulnerability-alerts" "Dependabot security updates:automated-security-fixes" "private vulnerability reporting:private-vulnerability-reporting"; do
    label=${item%%:*}; endpoint=${item#*:}
    if api "$base/$endpoint" >/dev/null; then state=enabled
    elif grep -qi 'HTTP 404' "$tmp/out" && [ "$endpoint" != private-vulnerability-reporting ]; then state=disabled
    else state=unknown; fi
    security_state "$label" "$state"
  done
  echo "Security posture: 6 probes ($security_clear clear, $security_blocked disabled, $security_unknown unverified)"
}
if [ "$team" = 1 ]; then
  . "$here/team.sh"
  team_security
  echo "$bad blocked, $open for you"
  [ "$bad" = 0 ]
  exit $?
fi

# The default branch, whatever it is called. Asks the remote, because a clone may not know
default=$(perl "$here/scripts/limit" 20 git -C "$project" ls-remote --symref origin HEAD 2>/dev/null | sed -n 's|^ref: refs/heads/\(.*\)[[:space:]]HEAD$|\1|p')
known=$(git -C "$project" symbolic-ref -q --short refs/remotes/origin/HEAD); known=${known#origin/}
[ -n "$default" ] || default=$known
[ -n "$default" ] || for b in main master; do git -C "$project" rev-parse -q --verify "refs/heads/$b" >/dev/null && default=$b && break; done
: "${default:=main}"

fresh() {
  [ -z "$tdir" ] || ft0=$(tnow)
  if [ ! -d "$tmp/base" ]; then
    git clone -q --no-local "$project" "$tmp/base" 2>/dev/null || { echo "cannot clone $project"; exit 2; }
    git -C "$tmp/base" config user.name verify; git -C "$tmp/base" config user.email verify@example.com
    git -C "$tmp/base" config commit.gpgsign false # a failed signature would look like a missing commit
    # As in a clone from GitHub, where the hooks look up the default branch
    if [ "$default" = main ] || [ "$default" = master ] || [ -n "$known" ]; then
      git -C "$tmp/base" update-ref "refs/remotes/origin/$default" "$(git -C "$project" rev-parse -q --verify "refs/remotes/origin/$default" || git -C "$project" rev-parse HEAD)" 2>/dev/null
      git -C "$tmp/base" symbolic-ref refs/remotes/origin/HEAD "refs/remotes/origin/$default"
    else git -C "$tmp/base" symbolic-ref -d refs/remotes/origin/HEAD 2>/dev/null; fi
    [ ! -f "$tmp/base/.worktreeinclude" ] ||
      git -C "$project" ls-files --others --ignored --exclude-from="$tmp/base/.worktreeinclude" | while IFS= read -r f; do
        mkdir -p "$tmp/base/$(dirname "$f")"; cp -p "$project/$f" "$tmp/base/$f"
      done
  fi
  n=$((n + 1)); c=$tmp/$n
  cp -Rp "$tmp/base" "$c" || { echo "cannot copy $project"; exit 2; }
  [ -z "$tdir" ] || trec fresh "$ft0" "$(tnow)" 0
}
limited() { # <seconds> <command ...>: ends a run that hangs, with everything it started
  s=$1; shift
  (cd "$c" && perl "$here/scripts/limit" "$s" "$@") >"$tmp/out" 2>&1 </dev/null
}
check() { limited "${1:-${LIMIT:-600}}" sh scripts/check.sh; }
must_be_red() { check; r=$?
  if [ $r = 0 ]; then fail "$1: check stayed green" "$tmp/out"; elif [ $r = 124 ]; then fail "$1: check never ended" "$tmp/out"; else ok "$1: check is red"; [ -z "$2" ] || tail -n 3 "$tmp/out" | sed 's/^/           /'; fi; }

[ -z "$tdir" ] || pt0=$(tnow)
echo "== Files"
fresh
cd "$c" || exit 2
[ -z "$(git -C "$project" status --porcelain)" ] || echo "Only the last commit counts, there are changes after it."
all=1
part() { eval "$2" >/dev/null 2>&1 || { fail "$1"; all=''; }; }
for f in scripts/check.sh scripts/try.sh scripts/stop.sh scripts/limit scripts/agent scripts/land.sh scripts/upkeep.sh .githooks/pre-push .agents/cleanup.md .agents/ticket.md .github/workflows/check.yml .github/workflows/copilot-setup-steps.yml .github/agents/maintainer.agent.md .github/copilot-instructions.md .github/dependabot.yml .github/PULL_REQUEST_TEMPLATE.md .github/ISSUE_TEMPLATE/task.yml .github/ISSUE_TEMPLATE/bug.yml .github/ISSUE_TEMPLATE/epic.yml AGENTS.md; do part "$f exists" "[ -s $f ]"; done
[ ! -f CLAUDE.md ] && [ ! -f .claude/settings.json ] || part "CLAUDE.md loads AGENTS.md" "grep -qx '@AGENTS.md' CLAUDE.md"
part ".env and .env.local are ignored" "git check-ignore -q --no-index .env && git check-ignore -q --no-index .env.local"
part ".env.example is not ignored" "! git check-ignore -q --no-index .env.example"
part "scripts and hooks keep LF, also on Windows" "! git check-attr eol -- scripts/check.sh scripts/try.sh scripts/stop.sh scripts/limit scripts/agent scripts/land.sh scripts/upkeep.sh .githooks/pre-push | grep -v ': lf$'"
part "no .env file is in git" "! git ls-files | grep -E '(^|/)\.env(\..*)?$' | grep -qv '\.example$'"

# Compare the committed list with the kit before using any paths from it.
if [ ! -s .agents/installed ]; then fail "snapshot: .agents/installed is missing. sh $here/snapshot.sh $project"
elif [ "$(head -n 1 .agents/installed)" != "Leftlane $(cat "$here/VERSION")" ]; then
  echo "           snapshot: installed was $(head -n 1 .agents/installed), this is $(cat "$here/VERSION"). Not compared"
elif ! sh "$here/snapshot.sh" --print . >"$tmp/installed" 2>"$tmp/out"; then
  fail "snapshot: cannot rebuild the list. Check the kit and run sh $here/snapshot.sh --print $project" "$tmp/out"
elif ! cmp -s "$tmp/installed" .agents/installed; then
  wrong=$(grep -vxFf .agents/installed "$tmp/installed" | cut -d' ' -f2- | paste -sd ' ' -)
  fail "snapshot: does not match what was installed: ${wrong:-unexpected entries or order}"
else
  own=$(sed 1d "$tmp/installed" | while read -r hash f; do [ "$(git hash-object --no-filters "$f" 2>/dev/null)" = "$hash" ] || printf ' %s' "$f"; done)
  ok "snapshot: $(head -n 1 .agents/installed)${own:+, changed by this project:$own}"
fi

w=.github/workflows/check.yml
if [ -f $w ]; then
  grep -v '^[[:space:]]*#' $w >"$tmp/workflow.yml"; w=$tmp/workflow.yml # a step in a comment does not run
  # Only what stands behind run:, on the same line or indented below it
  perl -ne 'if (defined $in) { if (/^(\s*)\S/ && length $1 <= $in) { undef $in } else { print; next } }
    if (/^(\s*(?:-\s+)?)run:\s*(.*)/) { if ($2 =~ /^[|>]/) { $in = length $1 } else { print "$2\n" } }' "$w" >"$tmp/runs"
  part "workflow runs scripts/check.sh" "grep -q 'scripts/check\.sh' $tmp/runs"
  part "workflow runs scripts/try.sh" "grep -q 'scripts/try\.sh' $tmp/runs"
  part "workflow runs on pull requests" "grep -q 'pull_request' $w && ! grep -q 'pull_request_target' $w"
  part "workflow has read-only permissions" "grep -q 'permissions:' $w && ! grep -Eq ':[[:space:]]*write' $w"
  part "workflow has a timeout" "grep -q 'timeout-minutes:' $w"
  part "workflow has no if: and no continue-on-error" "! grep -Eq '^[[:space:]-]*(if|continue-on-error):' $w"
  part "actions are pinned to a commit" "! grep -E 'uses:' $w | grep -v 'uses:[[:space:]]*\./' | grep -Evq '@[0-9a-f]{40}'"
fi
[ -z "$all" ] || ok "every file is there, and .env files stay out of git"

[ -z "$tdir" ] || { trec files "$pt0" "$(tnow)" "$bad"; pt0=$(tnow); }
echo "== Agents"
# <file> <event>: the command this agent runs when it wants to stop
stop_of() { jq -r --arg e "$2" '[.hooks[$e][]?.hooks[]?.command | select(contains("stop.sh"))][0] // empty' "$1" 2>/dev/null; }
agents=''
for a in Claude:.claude/settings.json:Stop Codex:.codex/hooks.json:Stop Gemini:.gemini/settings.json:AfterAgent; do
  f=${a#*:}; event=${f#*:}; f=${f%:*}; a=${a%%:*}
  [ -f "$f" ] || { echo "           $a is not set up"; continue; }
  if ! jq -e . "$f" >/dev/null 2>&1; then fail "$f is not valid JSON"; continue; fi
  if [ -n "$(stop_of "$f" $event)" ]; then agents="$agents $a:$f:$event"; else fail "$a: no $event hook in $f runs scripts/stop.sh"; fi
done
[ ! -f .gemini/settings.json ] || expect "Gemini: reads AGENTS.md" "jq -e '[.context.fileName] | flatten | index(\"AGENTS.md\")' .gemini/settings.json"
s=.claude/settings.json
if [ -f $s ]; then
  missing=$(jq -r --slurpfile have $s '.permissions.deny - ($have[0].permissions.deny // []) | join(", ")' "$here/$s" 2>/dev/null)
  expect "Claude: commands run in the sandbox without a question" "jq -e '.sandbox.enabled and .sandbox.autoAllowBashIfSandboxed' $s"
  if [ -z "$missing" ]; then ok "Claude: work and secrets that cannot be brought back are locked"; else fail "Claude: deny rules missing: $missing"; fi
fi
if [ -d .codex ]; then
  expect "Codex: commands run in the sandbox without a question" "grep -q '^sandbox_mode = \"workspace-write\"' .codex/config.toml"
  expect "Codex: work that cannot be brought back is locked" "[ -z \"\$(grep '^prefix_rule' '$here/.codex/rules/default.rules' | grep -vxFf .codex/rules/default.rules)\" ]"
fi
[ ! -f .claude/settings.json ] || echo "           Grok Build uses the files of Claude, but no sandbox of this setup"
if [ -f opencode.json ]; then
  expect "opencode: work that cannot be brought back is locked" "jq -e --slurpfile want '$here/opencode.json' '.permission.bash as \$have | \$want[0].permission.bash | to_entries | all(.value != \"deny\" or \$have[.key] == \"deny\")' opencode.json"
  you "opencode: no sandbox. Retry feedback requires the optional stop plugin. Run sh scripts/check.sh yourself"
fi
# Every session pays for these, so each has to have a reason
servers=$({ for f in .mcp.json .claude/settings.json .gemini/settings.json opencode.json; do jq -r '(.mcpServers // .mcp // {}) | keys[]' "$f"; done
  perl -ne 'print $1 // $2 // $3, "\n" if /^\s*\[?\s*mcp_servers\.(?:"([^"]+)"|\x27([^\x27]+)\x27|([\w-]+))/' .codex/config.toml .grok/config.toml; } 2>/dev/null | LC_ALL=C sort -u)
unnamed=$(echo "$servers" | while IFS= read -r s; do [ -z "$s" ] || S=$s perl -ne '$under = /mcp/i if /^#/; $found = 1 if ($under || /mcp/i || /server/i && /`\Q$ENV{S}\E`/) && /(?<![\w.-])\Q$ENV{S}\E(?![\w-])/; END { exit !$found }' AGENTS.md || printf ' %s' "$s"; done)
if [ -n "$unnamed" ]; then fail "MCP: AGENTS.md does not say what these are for:$unnamed. A line such as: MCP server \`name\`: what it is for"; else ok "MCP: no server without a reason"; fi
[ -n "$agents" ] || fail "no agent is set up"
case $(uname) in
Darwin) ok "sandbox: macOS brings it" ;;
Linux) # Claude Code sets up a second sandbox inside the first. Ubuntu can allow the first and refuse the second
  if ! command -v bwrap >/dev/null || ! command -v socat >/dev/null; then you "sandbox: install bubblewrap and socat, until then commands run without one"
  elif bwrap --unshare-user --ro-bind / / --dev /dev unshare --user --map-root-user true 2>/dev/null; then ok "sandbox: this machine can run it"
  else you "sandbox: AppArmor stops it, and commands of Claude Code may fail. See https://code.claude.com/docs/en/sandbox-troubleshooting"; fi ;;
*) you "sandbox: only under WSL2 on Windows" ;;
esac
case $agents in *Codex*) you "Codex: approve the hooks once with /hooks, it skips them silently until then" ;; esac
case $agents in *Gemini*) you "Gemini: trust the folder, and start it with --sandbox" ;; esac
start=$(jq -r '.hooks.SessionStart[]?.hooks[]?.command | select(contains(".githooks/"))' .claude/settings.json .codex/hooks.json .gemini/settings.json 2>/dev/null | head -n 1)

[ -z "$tdir" ] || { trec agents "$pt0" "$(tnow)" "$bad"; pt0=$(tnow); }
echo "== Push"
git init -q --bare "$tmp/remote.git"
git -C "$tmp/remote.git" config receive.shallowUpdate true # the project may be a shallow clone
push() { # <label> <commit>
  git checkout -q "$2" 2>/dev/null
  if git push -q --force "$tmp/remote.git" "HEAD:refs/heads/$default" >"$tmp/out" 2>&1; then fail "$1: went through"
  elif grep -qF "$default" "$tmp/out"; then ok "$1: refused"
  else fail "$1: failed for another reason" "$tmp/out"; fi
}
[ -z "$(git config core.hooksPath)" ] || echo "           git runs the hooks in $(git config core.hooksPath), so the lines of .githooks/pre-push have to be there"
if [ -n "$start" ]; then sh -c "$start" >/dev/null 2>&1
elif [ -f .githooks/pre-push ]; then cp -p .githooks/* .git/hooks/; fail "no SessionStart hook turns on the git hooks"; fi
[ "$default" = main ] || [ "$default" = master ] || [ -n "$known" ] || fail "this clone does not know its default branch: git remote set-head origin -a"
head=$(git rev-parse HEAD)
# A new repository gets its first commit that way, after that nobody pushes there
git push -q --no-verify "$tmp/remote.git" "$(git commit-tree -m old "HEAD^{tree}"):refs/heads/$default" 2>/dev/null
push "push to $default" "$head"
push "push to $default from the first commit" "$(git rev-list --max-parents=0 HEAD | tail -n 1)"
git checkout -q "$head"
git checkout -q -B verify-topic
expect "push to a branch works" "git push -q '$tmp/remote.git' HEAD:refs/heads/topic"
# Added and removed again: the files are clean, the history is not
printf 'ghp_%s\n' "$(printf '%036d' 0 | tr 0 a)" >verify-leak.txt; git add -f verify-leak.txt; git commit -q --no-verify -m leak
git rm -q verify-leak.txt; git commit -q --no-verify -m "leak removed"
if git push -q "$tmp/remote.git" HEAD:refs/heads/leak >"$tmp/out" 2>&1; then fail "push with a key in an older commit: went through"
elif grep -qi key "$tmp/out"; then ok "push with a key in an older commit: refused"
else fail "push with a key in an older commit: failed for another reason" "$tmp/out"; fi

[ -z "$tdir" ] || { trec push "$pt0" "$(tnow)" "$bad"; pt0=$(tnow); }
echo "== Check"
fresh
if check; then ok "good code: check is green"; [ -z "$tdir" ] || { trec check_good "$pt0" "$(tnow)" 0; pt0=$(tnow); }; else
  fail "good code: check is red, so the rest was not tried" "$tmp/out"
  [ -z "$tdir" ] || trec check_good "$pt0" "$(tnow)" 1
  echo; echo "$bad blocked, $open for you"; exit 1
fi

fresh
if ! limited "${LIMIT:-600}" sh scripts/try.sh; then fail "scripts/try.sh: using the project fails" "$tmp/out"
elif [ ! -s "$tmp/out" ]; then fail "scripts/try.sh: shows nothing"
else ok "scripts/try.sh: the project was used, look if it really runs it, and tries something that has to be refused"; tail -n 3 "$tmp/out" | sed 's/^/           /'; fi

[ -z "$tdir" ] || { trec check_try "$pt0" "$(tnow)" "$bad"; pt0=$(tnow); }
fresh; printf 'ghp_%s\n' "$(printf '%036d' 0 | tr 0 a)" >"$c/verify-leak.txt"
if check; then fail "token in a new file: check stayed green"
elif grep -q verify-leak "$tmp/out"; then ok "token in a new file: check is red and names it"
else fail "token in a new file: red, but the file is not named" "$tmp/out"; fi

# <Claude, Codex or Gemini> <session>: what the agent hears when it wants to stop. 0: it may, 2: it is sent back
wants_to_stop() {
  for w in $agents; do [ "${w%%:*}" = "$1" ] && break; done
  w=${w#*:}; run=$(stop_of "$c/${w%:*}" "${w#*:}")
  (cd "$c" && echo "{\"session_id\":\"$2\"}" | CLAUDE_PROJECT_DIR=$c perl "$here/scripts/limit" "${LIMIT:-600}" sh -c "$run") >"$tmp/answer" 2>"$tmp/out"
  r=$?
  [ $r = 0 ] || return 1
  if [ ! -s "$tmp/answer" ]; then return 0; fi
  jq -e . "$tmp/answer" >/dev/null 2>&1 || return 1
  ! jq -e '.decision == "block" and (.reason | length > 0)' "$tmp/answer" >/dev/null || return 2
}
first=''
for a in $agents; do
  a=${a%%:*}; : "${first:=$a}"
  wants_to_stop $a verify-$a; r=$?
  if [ $r = 2 ]; then ok "$a says done on red: sent back"; else fail "$a says done on red: not sent back" "$tmp/out"; fi
done
if [ -n "$first" ]; then
  wants_to_stop $first "verify-$first"; r2=$?; wants_to_stop $first "verify-$first"; r3=$?; wants_to_stop $first "verify-$first"; r4=$?
  if [ $r2$r3$r4 = 220 ]; then ok "after three tries it may stop, and says that it is red"; else fail "after three tries it may stop: got $r2 $r3 $r4, needs 2 2 0"; fi
  rm "$c/verify-leak.txt"; echo >"$c/verify-new.txt"
  if wants_to_stop $first verify-green; then ok "done on green: may stop"; else fail "done on green: may not stop" "$tmp/out"; fi
  printf 'ghp_%s\n' "$(printf '%036d' 0 | tr 0 a)" >"$c/verify-leak.txt"
  wants_to_stop $first verify-again; r=$?
  if [ $r = 2 ]; then ok "a change after green: checked again"; else fail "a change after green: not checked again"; fi
fi

[ -z "$tdir" ] || { trec check_token_stop "$pt0" "$(tnow)" "$bad"; pt0=$(tnow); }
# The test tool is gone: every program on PATH except that one
if [ -n "$tool" ]; then
  mkdir "$tmp/bin"
  masked=$(perl -e '
    my ($tool, $base) = @ARGV;
    my ($i, %done, @out) = (0);
    for my $d (split /:/, $ENV{PATH} // "") {
      next unless length $d && -d $d;
      if (-e "$d/$tool" || -l "$d/$tool") {
        my @st = stat $d;
        my $key = @st ? "$st[0]:$st[1]" : $d;
        if (exists $done{$key}) { push @out, $done{$key}; next; }
        my $nd = "$base/d" . ++$i;
        mkdir $nd or next;
        opendir my $dh, $d or next;
        while (defined(my $e = readdir $dh)) {
          next if $e eq "." || $e eq ".." || $e eq $tool || -d "$d/$e";
          symlink "$d/$e", "$nd/$e";
        }
        closedir $dh;
        $done{$key} = $nd;
        push @out, $nd;
      } else {
        push @out, $d;
      }
    }
    print join(":", @out);
  ' "$tool" "$tmp/bin")
  fresh; keep=$PATH; home=$HOME
  # An empty home too, because a check may look for the tool in ~/.cargo/bin or ~/.nvm
  mkdir "$tmp/home"
  PATH=$masked; HOME=$tmp/home; must_be_red "without $tool" show; PATH=$keep; HOME=$home

  [ -z "$tdir" ] || { trec check_without_tool "$pt0" "$(tnow)" "$bad"; pt0=$(tnow); }
  # The same tool hangs, and has started something else that hangs
  if [ -n "$first" ]; then
    mkdir "$tmp/hang-bin"
    printf '#!/bin/sh\nsleep 1000 &\necho $! >>"%s"\nwait\n' "$tmp/hung" >"$tmp/hang-bin/$tool"; chmod +x "$tmp/hang-bin/$tool"
    fresh; echo >"$c/verify-new.txt"
    keep=$PATH; PATH=$tmp/hang-bin:$masked; HOME=$tmp/home; export CHECK_LIMIT=${HANG:-5}
    wants_to_stop $first verify-hang; r=$?
    PATH=$keep; HOME=$home; unset CHECK_LIMIT
    left=''; [ ! -f "$tmp/hung" ] || while read -r p; do case $(ps -o stat= -p "$p" 2>/dev/null) in *Z*) continue ;; esac; if kill -0 "$p" 2>/dev/null; then kill "$p"; left=1; fi; done <"$tmp/hung"
    if [ ! -f "$tmp/hung" ]; then fail "$tool hangs: the check did not call it by that name"
    elif [ $r != 2 ]; then fail "$tool hangs: the agent is not sent back" "$tmp/out"
    elif [ -n "$left" ]; then fail "$tool hangs: something it started still runs"
    else ok "$tool hangs: stopped with all it started, and sent back"; fi
  fi
else fail "nobody knows if the check notices a missing test tool: name it with --tool"; fi
[ -z "$tdir" ] || { trec check_hang "$pt0" "$(tnow)" "$bad"; pt0=$(tnow); }

[ $# -ge 2 ] || fail "nobody knows if the check notices a mistake: give a patch that switches off every test, and one with a wrong result"
for patch; do
  case $patch in /*) ;; *) patch=$cwd/$patch ;; esac
  fresh
  if git -C "$c" apply "$patch" 2>"$tmp/out"; then must_be_red "$(basename "$patch")" show
  else fail "$(basename "$patch"): does not apply" "$tmp/out"; fi
done

[ -z "$tdir" ] || { trec check_patches "$pt0" "$(tnow)" "$bad"; pt0=$(tnow); }
echo "== AGENTS.md"
fresh
[ ! -f "$c/AGENTS.md" ] || [ "$(awk 'END { print NR }' "$c/AGENTS.md")" -le 30 ] || fail "AGENTS.md is over 30 lines"
# Drawn with lines, or a folder with names deeper below it
if perl -ne '$tree = 1 if /├─|└─|\|-- |`-- /; my ($in, $name) = /^([ \t]*)(?:[-*] )?`?([\w.-]+\/?)`?(?:\s+(?:#|[-:]\s).*)?\s*$/;
  $tree = 1 if defined $name && defined $deep && length $in > $deep; $deep = defined $name && $name =~ /\/$/ ? length $in : undef; END { exit !$tree }' "$c/AGENTS.md" 2>/dev/null; then fail "AGENTS.md has a directory tree"; else ok "AGENTS.md has no directory tree"; fi
shouts=$(perl -ne '$code = !$code if /^```/; next if $code; $w{$1} = 1 while /\b(IMPORTANT|MUST|CRITICAL|ALWAYS|NEVER)\b/g; END { print join " ", sort keys %w }' "$c/AGENTS.md" 2>/dev/null)
[ -z "$shouts" ] || you "AGENTS.md shouts: $shouts"
# Every line in a sh block is a command that has to work in a fresh clone
awk '/^```(sh|shell|bash|zsh)([ \t].*)?$/ { on = substr($1, 4); if (on == "shell") on = "sh"; next } /^```/ { on = "" } on && NF && !/^#/ { print on, $0 }' "$c/AGENTS.md" >"$tmp/commands" 2>/dev/null
[ -s "$tmp/commands" ] || fail "AGENTS.md has no commands in a sh block"
while IFS= read -r l <&3; do
  with=${l%% *} l=${l#* }
  if limited "${LIMIT:-600}" "$with" -c "$l"; then ok "works: $l"; else fail "does not work: $l" "$tmp/out"; fi
done 3<"$tmp/commands"

[ -z "$tdir" ] || { trec agents_md "$pt0" "$(tnow)" "$bad"; pt0=$(tnow); }
echo "== Jobs without you"
fresh
git -C "$c" commit -q --no-verify --allow-empty -m "Revert verify-broken"
git -C "$c" push -q --no-verify --force "$tmp/remote.git" "HEAD:refs/heads/$default" 2>/dev/null
git -C "$c" remote set-url origin "$tmp/remote.git"
if [ -f "$c/scripts/upkeep.sh" ]; then
  # Asked for the second look, it changes something too, which must not stay
  printf '#!/bin/sh\ncase "$1" in *"git diff "*) echo x >verify-look.txt; printf "%%s\\n" "%s" ;; *) echo "$1" >"%s"; echo x >verify-upkeep.txt ;; esac\n' '{\"findings\":[{\"severity\":\"nit\",\"message\":\"verify-found\"}]}' "$tmp/asked" >"$tmp/agent"; chmod +x "$tmp/agent"
  (cd "$c" && unset REVIEW_AGENT REVIEW_ISOLATION AGENT_BUDGET_SECONDS STRICT_PATHS CHECK_LIMIT TESTS && DRY=1 AGENT="$tmp/agent" perl "$here/scripts/limit" "${LIMIT:-600}" sh scripts/upkeep.sh cleanup) >"$tmp/out" 2>&1
  if grep -q 'verify-upkeep.txt' "$tmp/out" && [ -z "$(git -C "$c" status --porcelain)" ]; then ok "cleanup: a trial run would open a pull request"
  else fail "cleanup: a trial run does not get to a pull request" "$tmp/out"; fi
  if grep -q 'Revert verify-broken' "$tmp/asked" 2>/dev/null; then ok "cleanup: the agent hears what was reverted or fixed"; else fail "cleanup: the agent does not hear what was reverted or fixed"; fi
  if [ ! -f "$c/.agents/review.md" ]; then echo "           second look: switched off, there is no .agents/review.md"
  elif grep -q verify-found "$tmp/out" && ! grep -q verify-look "$tmp/out"; then ok "second look: reported, and changes nothing"
  else fail "second look: no report" "$tmp/out"; fi
  # A ticket from each form, on a GitHub that only pretends. The agent has to get every field
  mkdir "$tmp/gh"
  cat >"$tmp/gh/gh" <<'G'
#!/bin/sh
case "$*" in
"api user"*) echo me ;;
"issue list"*) echo 1 ;;
"issue view"*title*) echo Ticket ;;
"issue view"*body*) case "$*" in *comments*) ;; *) cat "$FORM" ;; esac ;;
"api "*"/issues -f"*) echo "2 22" ;;
"api "*sub_issue_id=*) echo "$*" >>"$FORM.tasks" ;;
"api "*blocked_by*issue_id*) echo "$*" >>"$FORM.tasks" ;;
"api "*) echo 0 ;;
esac
G
  # GitHub shows a form it cannot read to nobody, so read it as strictly as it does
  cat >"$tmp/form.pl" <<'P'
use CPAN::Meta::YAML; undef $/; my $f = CPAN::Meta::YAML->read_string(<STDIN>)->[0]; my %seen;
$f->{$_} or die "no $_\n" for qw(name description); ref $f->{body} eq "ARRAY" or die "no body\n";
for (@{ $f->{body} }) {
  ($_->{type} // "") =~ /^(markdown|textarea|input|dropdown|checkboxes|upload)$/ or die "unknown type\n"; next if $1 eq "markdown";
  my $l = $_->{attributes}{label} or die "a field without a label\n"; !$seen{$l}++ && !$seen{"id " . ($_->{id} // $l)}++ or die "$l: twice\n";
  print "### $l\n\nverify answer ", ++$n, "\n\n";
}
$n or die "no field\n";
P
  printf '#!/bin/sh\necho "$1" >"$FORM.prompt"\nprintf "Task: one\\n### Done when\\nx\\nTask: two\\n### Done when\\ny\\n"\n' >"$tmp/agent"; chmod +x "$tmp/gh/gh"
  epic_ok=''
  for f in task bug epic; do
    export FORM="$tmp/form-$f"; y=.github/ISSUE_TEMPLATE/$f.yml
    if ! perl "$tmp/form.pl" <"$c/$y" >"$FORM" 2>"$tmp/out"; then fail "ticket: $y is not a valid form" "$tmp/out"; continue; fi
    [ "$f" != epic ] || epic_ok=1
    (cd "$c" && unset REVIEW_AGENT REVIEW_ISOLATION AGENT_BUDGET_SECONDS STRICT_PATHS DRY LIMIT CHECK_LIMIT TESTS && PATH="$tmp/gh:$PATH" AGENT="$tmp/agent" perl "$here/scripts/limit" 60 sh scripts/upkeep.sh ticket) >"$tmp/out" 2>&1
    if [ -s "$FORM.prompt" ] && ! grep . "$FORM" | grep -vxFf "$FORM.prompt" | grep -q .; then ok "ticket: every field of $f.yml reaches the agent"
    else fail "ticket: the fields of $f.yml do not reach the agent" "$tmp/out"; fi
  done
  if [ -n "$epic_ok" ]; then expect "ticket: an epic becomes sub-issues" "[ \$(grep -c '/issues/1/sub_issues' '$FORM.tasks') = 2 ] && [ \$(grep -c '/dependencies/blocked_by' '$FORM.tasks') = 1 ]"; fi
  if crontab -l 2>/dev/null | grep -F "$project" | grep -q 'upkeep\.sh'; then ok "cleanup: runs on a schedule on this machine"
  else you "cleanup: no schedule on this machine. For Mondays at 7:37, add with crontab -e:
           37 7 * * 1 cd $project && PATH=$(dirname "$(command -v gh || echo /usr/local/bin/gh)"):\$PATH sh scripts/upkeep.sh cleanup >>.git/upkeep.log 2>&1"; fi
fi

[ -z "$tdir" ] || { trec jobs_upkeep "$pt0" "$(tnow)" "$bad"; pt0=$(tnow); }
echo "== GitHub"
repo=$(git -C "$project" config remote.origin.url | perl -0777 -ne '
  print $1 if m{\A(?:https://github\.com/|ssh://git\@github\.com/|git\@github\.com:)([\w-]+/[\w.-]+?)(?:\.git)?/?$}')
if [ -z "$repo" ]; then you "GitHub: there is no repository on GitHub yet, so nothing stops a red merge"
elif ! api "repos/$repo" >"$tmp/repo"; then you "GitHub: cannot read $repo, sign in with gh auth login"
else
  case $(api "repos/$repo/commits/$default/check-runs?check_name=check" --jq '.check_runs[0].conclusion // "none"') in
  success) ok "GitHub: the check ran on $default and is green" ;;
  none) you "GitHub: the check has not run on $default yet, merge the setup first" ;;
  *) fail "GitHub: the check on $default is not green" ;;
  esac
  if rules=$(api "repos/$repo/rules/branches/$default"); then
    if echo "$rules" | jq -e 'any(.[]; .type == "deletion") and any(.[]; .type == "non_fast_forward") and any(.[]; .type == "pull_request" and .parameters.dismiss_stale_reviews_on_push and .parameters.required_review_thread_resolution) and any(.[]; .type == "required_status_checks" and .parameters.strict_required_status_checks_policy and any(.parameters.required_status_checks[]; .context == "check"))' >/dev/null; then
      ok "GitHub: nothing gets into $default without a pull request and a green check"
      if ! ls "$project/.github/CODEOWNERS" "$project/CODEOWNERS" "$project/docs/CODEOWNERS" 2>/dev/null | grep -q .; then echo "           GitHub: no CODEOWNERS, so a change to the check itself is merged like any other. Look at it yourself"
      elif echo "$rules" | jq -e 'any(.[]; .type == "pull_request" and .parameters.require_code_owner_review)' >/dev/null; then ok "GitHub: the owners in CODEOWNERS have to approve"
      else you "GitHub: CODEOWNERS is there, but nobody has to approve. Turn on \"Require review from Code Owners\": https://github.com/$repo/settings/rules"; fi
    else you "GitHub: a red pull request can be merged. To change that: gh api -X POST repos/$repo/rulesets --input $here/ruleset.json"; fi
  elif grep -q 'Upgrade to' "$tmp/out"; then you "GitHub: a red pull request can be merged. Protection needs a public repository or a paid plan"
  else you "GitHub: cannot read the protection of $default: $(tail -n 1 "$tmp/out")"; fi
  if api "repos/$repo/vulnerability-alerts" >/dev/null && [ "$(api "repos/$repo/automated-security-fixes" --jq .enabled)" = true ]; then ok "Dependabot: reports known holes and opens the fix"
  elif grep -q 'HTTP 404' "$tmp/out" || [ ! -s "$tmp/out" ]; then you "Dependabot: gh api -X PUT repos/$repo/vulnerability-alerts && gh api -X PUT repos/$repo/automated-security-fixes"
  else you "Dependabot: cannot read if it is on: $(tail -n 1 "$tmp/out")"; fi
fi

[ -z "$tdir" ] || trec github "$pt0" "$(tnow)" "$bad"
echo; echo "$bad blocked, $open for you"
[ $bad = 0 ]
