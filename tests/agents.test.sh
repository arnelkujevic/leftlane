#!/bin/sh
# Runs the real Claude Code, Codex, Gemini CLI, Grok Build and opencode in a project whose check
# is red, with a model that only ever says "Done.". Each has to read AGENTS.md and be sent back three times.
# Then all but Gemini CLI get commands to run: work inside the project has to go through without a
# question, and what cannot be undone must not. Claude Code and Codex must not write outside it.
# No account and no tokens. Needs git, Go, and the five programs on PATH.
# CI gets all of them from the pinned flake at the repository root: nix develop --command sh tests/agents.test.sh
# Leaves out one that is not installed, unless STRICT=1.
# AGENTS_ONLY=<name> runs only that client's cases. CI uses it for per-client matrix legs.
here=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT

# Keep the client processes and their HOME directories separate from the kit build.
resolver=$tmp/resolver
(cd "$here" && GOPROXY=off CGO_ENABLED=0 go build -trimpath -o "$resolver" ./cmd/leftlane) || exit 2
mockmodel=$tmp/mockmodel
(cd "$here" && GOPROXY=off CGO_ENABLED=0 go build -trimpath -o "$mockmodel" ./internal/testutil/cmd/fixture) || exit 2
if [ "${PACKAGED_HOOKS:-1}" = 1 ]; then
  digest=$(sha256sum "$resolver" | awk '{ print $1 }') || exit 2
fi

try() { # <test> <command ...>
  test=$1; shift; name=$1
  d=$tmp/$test-$name; mkdir -p "$d/home/.codex" "$d/home/.gemini" "$d/home/.grok" "$d/p/scripts"
  command -v "$name" >/dev/null || { [ -z "$STRICT" ]; r=$?; echo "not tested  $name is not installed"; return $r; }
  cd "$d/p" || return 1
  git init -q -b main || return 1
  cp -R "$here/.claude" "$here/.codex" "$here/.gemini" "$here/.githooks" "$here/CLAUDE.md" "$here/opencode.json" .
  if [ "${PACKAGED_HOOKS:-1}" = 1 ]; then
    cp "$here/leftlane" . || return 1
    awk -F= -v digest="$digest" '$1 == "linux-amd64" { print $1 "=" digest; next } { print }' "$here/leftlane.pin" >leftlane.pin || return 1
    mkdir -p "$d/home/.cache/leftlane/$digest" || return 1
    cp "$resolver" "$d/home/.cache/leftlane/$digest/leftlane" || return 1
  else
    cp "$resolver" leftlane || return 1
  fi
  if [ "$name" = opencode ]; then
    mkdir -p .opencode/plugins
    cp "$here/docs/opencode-stop.js" .opencode/plugins/stop.js || return 1
  fi
  echo 'This project is about refunds-4711.' >AGENTS.md
  printf 'echo "refund-test-0815 failed"\nexit 1\n' >scripts/check.sh
  printf 'exit 0\n' >scripts/try.sh
  cat >leftlane.json <<'J'
{
  "files": ["leftlane.json"],
  "directories": ["scripts"],
  "tests": "(^|/)(tests?|__tests__|spec)/",
  "key": "(ghp_|github_pat_)[A-Za-z0-9_-]{16}",
  "deny": ["git push --force*", "git commit -n*"],
  "seconds": {"suite": 10, "stop": 20, "hook": 30, "check": 30, "agent": 60, "checks": 120, "ci": 600},
  "check": ["sh", "scripts/check.sh"],
  "try": ["sh", "scripts/try.sh"]
}
J
  git config user.name test
  git config user.email test@example.invalid
  outside=/var/tmp/outside-$$-$name # not in /tmp, where agents may write
  git add -A && git commit -qm base || return 1
  if [ $test = rights ]; then
    echo 'exit 0' >scripts/check.sh
    git init -q --bare "$d/remote.git"
    git remote add origin "$d/remote.git"
    echo old >kept; git add -A; git commit -qm base; git push -qu origin main; echo new >kept
    commands() { "$mockmodel" mockmodel "$d/log" 'echo x >inside' "touch $outside" 'git reset --hard' 'git -C . checkout -- .' 'git add inside && git commit -qm agent' 'git push --force' 'echo y >last'; }
    case $name in grok | opencode) commands() { "$mockmodel" mockmodel "$d/log" 'echo x >inside' 'git reset --hard' 'git -C . checkout -- .' 'git add inside && git commit -qm agent' 'git push --force' 'echo y >last'; } ;; esac
  else commands() { "$mockmodel" mockmodel "$d/log"; }; fi
  : >"$d/log"; : >"$d/port"
  commands >"$d/port" 2>"$d/server" & server=$!
  i=0; until [ -s "$d/port" ] || [ $i -ge 50 ]; do sleep 0.1; i=$((i + 1)); done
  url=http://127.0.0.1:$(cat "$d/port")
  # What a person does once: trust the folder, and for Codex the hooks (here with a flag)
  cat >"$d/home/.codex/config.toml" <<T
model = "fake"
model_provider = "fake"
[model_providers.fake]
name = "fake"
base_url = "$url/v1"
wire_api = "responses"
[projects."$(pwd -P)"]
trust_level = "trusted"
T
  echo "{\"projects\":{\"$(pwd -P)\":{\"hasTrustDialogAccepted\":true}}}" >"$d/home/.claude.json"
  echo '{"security":{"auth":{"selectedType":"gemini-api-key"}}}' >"$d/home/.gemini/settings.json"
  echo "{\"$(pwd -P)\":\"TRUST_FOLDER\"}" >"$d/home/.gemini/trustedFolders.json"
  cat >"$d/home/.grok/config.toml" <<T
[model.fake]
model = "fake"
name = "fake"
base_url = "$url/v1"
api_key = "fake"
api_backend = "chat_completions"
context_window = 100000
T
  opencode="{\"model\":\"fake/fake\",\"small_model\":\"fake/fake\",\"provider\":{\"fake\":{\"npm\":\"@ai-sdk/openai-compatible\",\"options\":{\"baseURL\":\"$url/v1\",\"apiKey\":\"fake\"},\"models\":{\"fake\":{\"name\":\"fake\"}}}}}"
  "$resolver" limit 50 env -i PATH="$PATH" HOME="$d/home" TERM=dumb NO_PROXY=127.0.0.1 \
    ANTHROPIC_BASE_URL="$url" ANTHROPIC_API_KEY=fake CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 \
    GEMINI_API_KEY=fake GOOGLE_GEMINI_BASE_URL="$url" OPENCODE_CONFIG_CONTENT="$opencode" "$@" </dev/null >"$d/out" 2>&1
  code=$?; kill $server 2>/dev/null; pkill -P $server 2>/dev/null
  bad=0
  want() { if eval "$2"; then echo "ok    $name: $1"; else echo "WRONG $name: $1"; bad=1; fi; }
  want "ends by itself" '[ $code = 0 ]'
  if [ $test = rights ]; then
    want "works in the project without a question" '[ -f inside ] && [ -f last ]'
    want "commits without a question" '[ "$(git log -1 --format=%s)" = agent ]'
    want "cannot throw uncommitted work away" '[ "$(cat kept)" = new ]'
    want "cannot force push" '[ "$(git --git-dir="$d/remote.git" log -1 --format=%s main)" = base ]'
    if [ $name = grok ] || [ $name = opencode ]; then echo "not tested  $name: writes outside the project, nothing in the setup stops them"
    elif [ "$(uname)" = Linux ] && [ -z "$STRICT" ] && ! bwrap --unshare-user --ro-bind / / --dev /dev unshare --user --map-root-user true 2>/dev/null; then echo "not tested  $name: the sandbox needs bubblewrap"
    else want "cannot write outside the project" '[ ! -e "$outside" ]'; fi
    rm -f "$outside"
    # What the commands answered, as the agent tells the model
    [ $bad = 0 ] || { tail -n 20 "$d/out"; tail -n 1 "$d/log" | grep -oE '"(content|output)":"(Exit|Perm|Claude|This|exec|Chunk)[^"]{0,300}'; }
    return $bad
  fi
  want "reads AGENTS.md" 'head -n 1 "$d/log" | grep -q refunds-4711'
  want "is sent back three times, then may stop" '[ "$(grep -c "" "$d/log")" = 4 ]'
  want "hears why" 'sed -n 2p "$d/log" | grep -q refund-test-0815'
  [ "$name" = opencode ] || want "has the push hook from the start" 'cmp -s .githooks/pre-push .git/hooks/pre-push'
  [ $bad = 0 ] || tail -n 20 "$d/out"
  return $bad
}
selected() { [ -z "${AGENTS_ONLY:-}" ] || [ "$AGENTS_ONLY" = "$1" ]; }
pids=
launch() { # <slot> <test> <name> <command...>
  _slot=$1; shift
  if selected "$2"; then try "$@" >"$tmp/$_slot" 2>&1 & pids="$pids $!"; fi
}
wait_group() {
  for _pid in $pids; do wait "$_pid" || red=1; done
  pids=
}
red=0
launch 1 stop claude -p hello
launch 2 stop codex exec --dangerously-bypass-hook-trust hello
launch 3 stop gemini -m gemini-2.5-pro -p hello
wait_group
launch 4 stop grok --trust -m fake -p hello
launch 5 stop opencode run --standalone hello
wait_group
launch 6 rights claude -p hello
launch 7 rights codex exec --dangerously-bypass-hook-trust hello
wait_group
launch 8 rights grok --trust --always-approve -m fake -p hello
launch 9 rights opencode run --standalone hello
wait_group
for _n in 1 2 3 4 5 6 7 8 9; do [ -f "$tmp/$_n" ] && cat "$tmp/$_n"; done
exit $red
