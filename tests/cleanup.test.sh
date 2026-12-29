#!/bin/sh
# Verifies cleanup dry-run performs zero remote writes and leaves the checkout clean.
here=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
unset DRY LIMIT CHECK_LIMIT TESTS REVIEW_AGENT REVIEW_ISOLATION AGENT_BUDGET_SECONDS STRICT_PATHS
export GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com

bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "WRONG $1"; cat "$tmp/out" 2>/dev/null; bad=1; fi; }

mkdir -p "$tmp/bin"
cat >"$tmp/bin/gh" <<'G'
#!/bin/sh
echo "$*" >>"$GH_LOG"
exit 1
G
cat >"$tmp/bin/agent" <<'A'
#!/bin/sh
echo x >cleanup-trial.txt
echo "Cleaned up"
A
chmod +x "$tmp/bin/gh" "$tmp/bin/agent"

git init -q --bare -b main "$tmp/remote.git"
git clone -q "$tmp/remote.git" "$tmp/p" 2>/dev/null
cd "$tmp/p" || exit 2
git checkout -q -B main
mkdir scripts .agents
cp -p "$here"/scripts/* scripts/
cp "$here"/.agents/*.md .agents/
printf '#!/bin/sh\necho ok\n' >scripts/check.sh
printf '#!/bin/sh\necho ok\n' >scripts/try.sh
git add .
git commit -qm base
git push -q origin main
git remote set-head origin -a >/dev/null
before=$(git ls-remote "$tmp/remote.git" refs/heads/main)

GH_LOG="$tmp/gh.log" AGENT="$tmp/bin/agent" PATH="$tmp/bin:$PATH" DRY=1 sh scripts/upkeep.sh cleanup >"$tmp/out" 2>&1
rc=$?
after=$(git ls-remote "$tmp/remote.git" refs/heads/main)
want "cleanup dry run exits 0 and prints trial draft" '[ "$rc" = 0 ] && grep -q "would open a pull request" "$tmp/out"'
want "cleanup dry run performs zero remote gh calls" '[ ! -s "$tmp/gh.log" ] && [ "$before" = "$after" ]'
want "cleanup dry run leaves checkout clean" '[ -z "$(git status --porcelain)" ]'

DRY=1 sh scripts/upkeep.sh ticket 1 >"$tmp/out" 2>&1
rc=$?
want "DRY rejects explicit ticket number with exit 2" '[ "$rc" = 2 ]'
exit $bad
