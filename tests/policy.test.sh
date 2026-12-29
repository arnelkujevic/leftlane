#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [ "$#" = 0 ]; then
  sh scripts/render-policy.sh --check
  GOPROXY=off CGO_ENABLED=0 go build -trimpath -o "$tmp/leftlane" ./cmd/leftlane
else
  cp -p "$1" "$tmp/leftlane"
fi
"$tmp/leftlane" policy --check
echo "ok    the kit matches scripts/policy.json"
for f in scripts/check.sh scripts/stop.sh scripts/upkeep.sh scripts/land.sh scripts/policy.json \
         .githooks/pre-push .github/workflows/check.yml .claude/settings.json .codex/hooks.json .gemini/settings.json opencode.json; do
  mkdir -p "$tmp/$(dirname "$f")"
  cp "$f" "$tmp/$f"
done
cd "$tmp"
stale() {
  if ./leftlane policy --check >report 2>&1; then echo 'WRONG stale policy passed'; exit 1; fi
  for f do
    grep -Fxq "$f differs from scripts/policy.json. Fix: sh scripts/render-policy.sh --write" report ||
      { echo "WRONG missed $f"; cat report; exit 1; }
    echo "ok    names the stale rule in $f and how to fix it"
  done
  ./leftlane policy --write
  ./leftlane policy --check
}

# The lock list before 9566c79, including the original directory order.
perl -pi -e 's{ -- .* \| paste}{ -- scripts/check.sh scripts/try.sh scripts/stop.sh scripts/limit scripts/agent scripts/land.sh scripts/upkeep.sh .github .githooks .agents .claude .codex .gemini opencode.json AGENTS.md CLAUDE.md CODEOWNERS docs/CODEOWNERS | paste} if /locks=/' scripts/land.sh
stale scripts/land.sh

# Before 007c8c5 both scanners missed token prefixes and both clients lacked git -C denials.
perl -pi -e 's/gh\[opsur\]_/ghp_/' scripts/check.sh .githooks/pre-push
for f in .claude/settings.json opencode.json; do
  perl -ni -e 'print unless /git -C \* /' "$f"
done
stale .githooks/pre-push scripts/check.sh .claude/settings.json opencode.json
perl -pi -e 's/REVIEW/OLD/ if /grep -E/' scripts/stop.sh
perl -pi -e 's/test_/old_/ if /^tests=/' scripts/upkeep.sh
perl -pi -e 's/timeout-minutes: \d+/timeout-minutes: 1/' .github/workflows/check.yml
perl -pi -e 's/"timeout": \d+/"timeout": 1/' .gemini/settings.json
perl -pi -e 's/CHECK_LIMIT:-[0-9]+/CHECK_LIMIT:-1/' scripts/stop.sh
stale scripts/stop.sh scripts/upkeep.sh .github/workflows/check.yml .gemini/settings.json

jq '.permissions.deny += ["Bash(deploy *)"]' .claude/settings.json >next; mv next .claude/settings.json
jq '.permission.bash["deploy *"] = "deny" | .permission.bash["git -C * clean *"] = "allow"' opencode.json >next; mv next opencode.json
jq '.permission.bash | keys_unsorted' opencode.json >order
./leftlane policy --write
./leftlane policy --check
jq '.permission.bash | keys_unsorted' opencode.json | cmp order -
jq -e '.permissions.deny | index("Bash(deploy *)")' .claude/settings.json >/dev/null
jq -e '.permission.bash["deploy *"] == "deny" and .permission.bash["git -C * clean *"] == "deny"' opencode.json >/dev/null
echo "ok    restores required rules and keeps additional restrictions"

jq '.seconds.hook = 701' scripts/policy.json >next; mv next scripts/policy.json
./leftlane policy --write
for f in .claude/settings.json .codex/hooks.json; do
  jq -e '.hooks.Stop[0].hooks[0].timeout == 701' "$f" >/dev/null
done
jq -e '.hooks.AfterAgent[0].hooks[0].timeout == 701000' .gemini/settings.json >/dev/null
echo "ok    one hook deadline in seconds and milliseconds"
jq '.seconds.hook = .seconds.stop' scripts/policy.json >next; mv next scripts/policy.json
if ./leftlane policy --write >report 2>&1; then echo 'WRONG hook can expire before stop'; exit 1; fi
grep -q 'suite < stop < hook' report
echo "ok    refuses a hook deadline with no time to report the result"
