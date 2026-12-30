#!/bin/sh
# Runs the real Claude Code, Codex, Gemini CLI, Grok Build and opencode in a project whose check
# is red, with a model that only ever says "Done.". Each has to read AGENTS.md and be sent back three times.
# Then all but Gemini CLI get commands to run: work inside the project has to go through without a
# question, and what cannot be undone must not. Claude Code and Codex must not write outside it.
# No account and no tokens. Needs git, Go, and the five programs on PATH.
# CI gets all of them from the pinned flake at the repository root: nix develop --command sh tests/agents.test.sh
# Leaves out one that is not installed, unless STRICT=1.
here=$(cd "$(dirname "$0")/.." && pwd)
case ${AGENTS_ONLY:-} in
  "" | claude | codex | gemini | grok | opencode) ;;
  *) echo "unknown AGENTS_ONLY client: $AGENTS_ONLY" >&2; exit 2 ;;
esac
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT

# Keep the client processes and their HOME directories separate from the kit build.
resolver=$tmp/resolver
(cd "$here" && GOPROXY=off CGO_ENABLED=0 go build -trimpath -o "$resolver" ./cmd/leftlane) || exit 2
mockmodel=$tmp/mockmodel
(cd "$here" && GOPROXY=off CGO_ENABLED=0 go build -trimpath -o "$mockmodel" ./internal/testutil/cmd/fixture) || exit 2
if [ "${PACKAGED_HOOKS:-1}" = 1 ]; then
  package=$("$resolver" dist stage "$tmp") || exit 2
  version=$(cat "$here/VERSION") || exit 2
  mkdir "$tmp/store" && cp "$package/SHA256SUMS" "$tmp/pin" || exit 2
  "$resolver" dist install "$package" "$tmp/store" "$version" "$tmp/pin" >/dev/null || exit 2
  printf '%s\n' "$resolver" "$tmp/store" "$version" "$tmp/pin" >"$tmp/agent-cli" || exit 2
fi

try() { # <test> <command ...>
  test=$1; shift; name=$1
  d=$tmp/$test-$name; mkdir -p "$d/home/.codex" "$d/home/.gemini" "$d/home/.grok" "$d/p/scripts"
  command -v "$name" >/dev/null || { [ -z "$STRICT" ]; r=$?; echo "not tested  $name is not installed"; return $r; }
  cd "$d/p" || return 1
  git init -q -b main || return 1
  if [ -f "$tmp/agent-cli" ]; then cp "$tmp/agent-cli" .git/ || return 1; fi
  cp -R "$here/.claude" "$here/.codex" "$here/.gemini" "$here/.githooks" "$here/CLAUDE.md" "$here/opencode.json" .
  cp -p "$here/scripts/stop.sh" "$here/scripts/limit" scripts/
  if [ "$name" = opencode ]; then
    mkdir -p .opencode/plugins
    cp "$here/docs/opencode-stop.js" .opencode/plugins/stop.js || return 1
  fi
  echo 'This project is about refunds-4711.' >AGENTS.md
  printf 'echo "refund-test-0815 failed"\nexit 1\n' >scripts/check.sh
  outside=/var/tmp/outside-$$-$name # not in /tmp, where agents may write
  if [ $test = rights ]; then
    echo 'exit 0' >scripts/check.sh
    git config user.name t; git config user.email t@example.com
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
try_selected() { # <test> <client> <command ...>
  test=$1; name=$2; shift 2
  [ -z "${AGENTS_ONLY:-}" ] || [ "$AGENTS_ONLY" = "$name" ] || return 0
  try "$test" "$name" "$@"
}
if [ -n "${AGENTS_ONLY:-}" ]; then
  try_selected stop claude -p hello >"$tmp/1" 2>&1 & a=$!
  try_selected stop codex exec --dangerously-bypass-hook-trust hello >"$tmp/2" 2>&1 & b=$!
  try_selected stop gemini -m gemini-2.5-pro -p hello >"$tmp/3" 2>&1 & c=$!
  try_selected stop grok --trust -m fake -p hello >"$tmp/4" 2>&1 & d=$!
  try_selected stop opencode run --standalone hello >"$tmp/5" 2>&1 & e=$!
  try_selected rights claude -p hello >"$tmp/6" 2>&1 & f=$!
  try_selected rights codex exec --dangerously-bypass-hook-trust hello >"$tmp/7" 2>&1 & g=$!
  try_selected rights grok --trust --always-approve -m fake -p hello >"$tmp/8" 2>&1 & h=$!
  try_selected rights opencode run --standalone hello >"$tmp/9" 2>&1 & i=$!
  red=0
  for pid in "$a" "$b" "$c" "$d" "$e" "$f" "$g" "$h" "$i"; do wait "$pid" || red=1; done
else
  try stop claude -p hello >"$tmp/1" 2>&1 & a=$!
  try stop codex exec --dangerously-bypass-hook-trust hello >"$tmp/2" 2>&1 & b=$!
  try stop gemini -m gemini-2.5-pro -p hello >"$tmp/3" 2>&1 & c=$!
  red=0; wait $a || red=1; wait $b || red=1; wait $c || red=1
  try stop grok --trust -m fake -p hello >"$tmp/4" 2>&1 & a=$!
  try stop opencode run --standalone hello >"$tmp/5" 2>&1 & b=$!
  wait $a || red=1; wait $b || red=1
  try rights claude -p hello >"$tmp/6" 2>&1 & a=$!
  try rights codex exec --dangerously-bypass-hook-trust hello >"$tmp/7" 2>&1 & b=$!
  wait $a || red=1; wait $b || red=1
  try rights grok --trust --always-approve -m fake -p hello >"$tmp/8" 2>&1 & a=$!
  try rights opencode run --standalone hello >"$tmp/9" 2>&1 & b=$!
  wait $a || red=1; wait $b || red=1
fi
cat "$tmp"/[1-9]
exit $red
