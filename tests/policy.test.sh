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
expect_workflow_line '          LEFTLANE_TIMINGS: ${{ runner.temp }}/leftlane-timings' 'check records gate timings in CI'
expect_workflow_line '        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2' 'check uploads gate timings'
expect_workflow_line '          retention-days: 7' 'gate timings expire after a week'
expect_workflow_line '      - if: always()' 'timings upload also runs on failure'
agents=.github/workflows/agents.yml
grep -Fqx '      - uses: DeterminateSystems/nix-installer-action@3138316df39ed29be04236d7ffc686fa525866aa # v23' "$agents" || { echo "FAIL  agents installs Nix"; exit 1; }
echo "ok    agents installs Nix"
grep -Fqx "      - run: nix --extra-experimental-features 'nix-command flakes' develop --command env STRICT=1 sh tests/agents.test.sh" "$agents" || { echo "FAIL  agents tests run inside the flake shell"; exit 1; }
echo "ok    agents tests run inside the flake shell"
if grep -Fq 'npm install' "$agents" .github/workflows/check.yml; then
  echo "FAIL  no workflow installs with npm"
  exit 1
fi
echo "ok    no workflow installs with npm"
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
