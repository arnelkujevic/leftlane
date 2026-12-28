#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
sh scripts/render-policy.sh --check
echo "ok    the kit matches scripts/policy.json"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
for f in scripts/check.sh scripts/stop.sh scripts/upkeep.sh scripts/land.sh scripts/render-policy.sh scripts/policy.json \
         .githooks/pre-push .github/workflows/check.yml .claude/settings.json .codex/hooks.json .gemini/settings.json opencode.json; do
  mkdir -p "$tmp/$(dirname "$f")"
  cp "$f" "$tmp/$f"
done
cd "$tmp"
# The old land list lacked REVIEW.md. stop and upkeep agreed with each other, so parity still passed.
perl -pi -e 's/ REVIEW\.md / / if /locks=/' scripts/land.sh
perl -pi -e 's/REVIEW/OLD/ if /grep -E/' scripts/stop.sh
perl -pi -e 's/test_/old_/ if /^tests=/' scripts/upkeep.sh
perl -pi -e 's/gh\[opsur\]_/ghp_/' .githooks/pre-push
perl -pi -e 's/timeout-minutes: \d+/timeout-minutes: 1/' .github/workflows/check.yml
perl -pi -e 's/"timeout": \d+/"timeout": 1/' .gemini/settings.json
for f in .claude/settings.json opencode.json; do
  perl -ni -e 'print unless /git -C \* clean \*/' "$f"
done
if sh scripts/render-policy.sh --check >report; then echo 'WRONG stale policy passed'; exit 1; fi
for f in scripts/land.sh scripts/stop.sh scripts/upkeep.sh .githooks/pre-push .github/workflows/check.yml \
         .gemini/settings.json .claude/settings.json opencode.json; do
  grep -F "$f differs" report | grep -q 'render-policy.sh --write' || { echo "WRONG missed $f"; cat report; exit 1; }
  echo "ok    names the stale rule in $f and how to fix it"
done

jq '.permission.bash["deploy *"] = "deny"' opencode.json >next; mv next opencode.json
sh scripts/render-policy.sh --write
sh scripts/render-policy.sh --check
jq -e '.permission.bash["deploy *"] == "deny" and .permission.bash["git -C * clean *"] == "deny"' opencode.json >/dev/null
echo "ok    restores required rules and keeps additional restrictions"

jq '.seconds.hook = 701' scripts/policy.json >next; mv next scripts/policy.json
sh scripts/render-policy.sh --write
for f in .claude/settings.json .codex/hooks.json; do
  jq -e '.hooks.Stop[0].hooks[0].timeout == 701' "$f" >/dev/null
done
jq -e '.hooks.AfterAgent[0].hooks[0].timeout == 701000' .gemini/settings.json >/dev/null
echo "ok    one hook deadline in seconds and milliseconds"
jq '.seconds.hook = .seconds.stop' scripts/policy.json >next; mv next scripts/policy.json
if sh scripts/render-policy.sh --write >report 2>&1; then echo 'WRONG hook can expire before stop'; exit 1; fi
grep -q 'suite < stop < hook' report
echo "ok    refuses a hook deadline with no time to report the result"
