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
GOPROXY=off go build -trimpath -o "$tmp/fixture" ./internal/testutil/cmd/fixture
cd "$tmp"
exec ./fixture policy
