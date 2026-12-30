#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
workflow=.github/workflows/check.yml
expect_workflow_line() {
  grep -Fqx "$1" "$workflow" || { echo "FAIL  $2"; exit 1; }
  echo "ok    $2"
}
expect_workflow_line '  pull_request:' 'check still runs on every pull request'
expect_workflow_line '  push:' 'check still has its push trigger'
expect_workflow_line '    branches: [main]' 'main pushes still run the check'
expect_workflow_line 'concurrency:' 'superseded checks share a concurrency group'
expect_workflow_line '  group: ${{ github.workflow }}-${{ github.ref }}' 'concurrency is scoped to the workflow and ref'
expect_workflow_line '  cancel-in-progress: true' 'superseded check runs are cancelled'
if grep -Eq '^[[:space:]]+(types|paths):' "$workflow"; then
  echo "FAIL  check has no event filters"
  exit 1
fi
echo "ok    check has no event filters"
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
