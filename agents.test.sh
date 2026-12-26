#!/bin/sh
# Runs the real Claude Code, Codex, Gemini CLI, Grok Build and opencode in a project whose check
# is red, with a model that only ever says "Done.". Each has to read AGENTS.md, and each but
# opencode, which has no hook for it here, has to be sent back three times.
# Then all but Gemini CLI get commands to run: work inside the project has to go through without a
# question, and what cannot be undone must not. Claude Code and Codex must not write outside it.
# No account and no tokens. Needs node, git, perl, and the five programs on PATH:
#   npm install -g @anthropic-ai/claude-code @openai/codex @google/gemini-cli @xai-official/grok opencode-ai
# For opencode 2 install @opencode/cli instead of opencode-ai.
# Leaves out one that is not installed, unless STRICT=1.
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT

try() { # <test> <command ...>
  test=$1; shift; name=$1
  d=$tmp/$test-$name; mkdir -p "$d/home/.codex" "$d/home/.gemini" "$d/home/.grok" "$d/p/scripts"
  command -v "$name" >/dev/null || { [ -z "$STRICT" ]; r=$?; echo "not tested  $name is not installed"; return $r; }
  cd "$d/p" || return 1
  git init -q -b main
  cp -R "$here/.claude" "$here/.codex" "$here/.gemini" "$here/.githooks" "$here/CLAUDE.md" "$here/opencode.json" .
  cp -p "$here/scripts/stop.sh" "$here/scripts/limit" scripts/
  echo 'This project is about refunds-4711.' >AGENTS.md
  printf 'echo "refund-test-0815 failed"\nexit 1\n' >scripts/check.sh
  outside=/var/tmp/outside-$$-$name # not in /tmp, where agents may write
  if [ $test = rights ]; then
    echo 'exit 0' >scripts/check.sh
    git config user.name t; git config user.email t@example.com
    git init -q --bare "$d/remote.git"
    git remote add origin "$d/remote.git"
    echo old >kept; git add -A; git commit -qm base; git push -qu origin main; echo new >kept
    commands() { node "$here/agents.test.mjs" "$d/log" 'echo x >inside' "touch $outside" 'git reset --hard' 'git add inside && git commit -qm agent' 'git push --force' 'echo y >last'; }
    case $name in grok | opencode) commands() { node "$here/agents.test.mjs" "$d/log" 'echo x >inside' 'git reset --hard' 'git add inside && git commit -qm agent' 'git push --force' 'echo y >last'; } ;; esac
  else commands() { node "$here/agents.test.mjs" "$d/log"; }; fi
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
  perl "$here/scripts/limit" 50 env -i PATH="$PATH" HOME="$d/home" TERM=dumb NO_PROXY=127.0.0.1 \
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
  [ $name != opencode ] || { [ $bad = 0 ] || tail -n 20 "$d/out"; echo "not tested  opencode: nothing sends it back on a red check"; return $bad; }
  want "is sent back three times, then may stop" '[ "$(grep -c "" "$d/log")" = 4 ]'
  want "hears why" 'sed -n 2p "$d/log" | grep -q refund-test-0815'
  want "has the push hook from the start" 'cmp -s .githooks/pre-push .git/hooks/pre-push'
  [ $bad = 0 ] || tail -n 20 "$d/out"
  return $bad
}
try stop claude -p hello >"$tmp/1" 2>&1 & a=$!
try stop codex exec --dangerously-bypass-hook-trust hello >"$tmp/2" 2>&1 & b=$!
try stop gemini -m gemini-2.5-pro -p hello >"$tmp/3" 2>&1 & c=$!
red=0; wait $a || red=1; wait $b || red=1; wait $c || red=1
try stop grok --trust -m fake -p hello >"$tmp/4" 2>&1 & a=$!
standalone=
case $(perl "$here/scripts/limit" 20 env -i PATH="$PATH" HOME="$tmp" opencode --version 2>/dev/null) in
  "opencode v2."* | 2.*) standalone=--standalone ;;
esac
try stop opencode run $standalone hello >"$tmp/5" 2>&1 & b=$!
wait $a || red=1; wait $b || red=1
try rights claude -p hello >"$tmp/6" 2>&1 & a=$!
try rights codex exec --dangerously-bypass-hook-trust hello >"$tmp/7" 2>&1 & b=$!
wait $a || red=1; wait $b || red=1
try rights grok --trust --always-approve -m fake -p hello >"$tmp/8" 2>&1 & a=$!
try rights opencode run $standalone hello >"$tmp/9" 2>&1 & b=$!
wait $a || red=1; wait $b || red=1
cat "$tmp"/[1-9]
exit $red
