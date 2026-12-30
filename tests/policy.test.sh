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
expect_workflow_line '  check:' 'required check context remains named check'
expect_workflow_line '      - name: Prepare check timings' 'timing directory is prepared before the gate'
expect_workflow_line '        run: mkdir -p "$RUNNER_TEMP/leftlane-check-timings"' 'timing directory lives under runner temp'
expect_workflow_line '          LEFTLANE_TIMINGS: ${{ runner.temp }}/leftlane-check-timings' 'check records timings in that directory'
expect_workflow_line '        run: sh scripts/check.sh' 'check command stays unchanged'
expect_workflow_line '      - name: Summarize check timings' 'job summary lists slow suites'
expect_workflow_line '      - name: Upload check timings' 'timing TSVs are uploaded'
expect_workflow_line '        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2' 'artifact action is pinned'
expect_workflow_line '          if-no-files-found: warn' 'missing timing files only warn'
expect_workflow_line '          retention-days: 7' 'timing artifact retention is seven days'
expect_workflow_line '            ${{ runner.temp }}/leftlane-check-timings/steps.tsv' 'step timing file is uploaded'
expect_workflow_line '            ${{ runner.temp }}/leftlane-check-timings/suites.tsv' 'suite timing file is uploaded'
if [ "$(grep -Fxc '        if: always()' "$workflow")" != 2 ]; then
  echo "FAIL  summary and upload run after a failed check"
  exit 1
fi
echo "ok    summary and upload run after a failed check"
if [ "$(grep -Fxc '        continue-on-error: true' "$workflow")" != 2 ]; then
  echo "FAIL  timing steps cannot change the gate verdict"
  exit 1
fi
echo "ok    timing steps cannot change the gate verdict"
if ! grep -Fq 'head -n 5' "$workflow"; then
  echo "FAIL  summary lists the five slowest suites"
  exit 1
fi
echo "ok    summary lists the five slowest suites"
if grep -Eq '^[[:space:]]+(types|paths):' "$workflow"; then
  echo "FAIL  check has no event filters"
  exit 1
fi
echo "ok    check has no event filters"
agents=.github/workflows/agents.yml
grep -Fqx '      - uses: DeterminateSystems/nix-installer-action@3138316df39ed29be04236d7ffc686fa525866aa # v23' "$agents" || { echo "FAIL  agents installs Nix"; exit 1; }
echo "ok    agents installs Nix"
if [ "$(grep -Fxc '          nix --extra-experimental-features "nix-command flakes" develop .#${{ matrix.client }} --command sh -c ' "$agents")" != 1 ]; then
  echo "FAIL  one Nix flake shell runs both hook modes"
  exit 1
fi
echo "ok    both agent hook modes share one client flake shell"
mode_prefix='            if AGENTS_ONLY=${{ matrix.client }} PACKAGED_HOOKS='
for mode in 0 1; do
  if ! grep -Fqx "${mode_prefix}${mode} STRICT=1 sh tests/agents.test.sh; then" "$agents"; then
    echo "FAIL  agent mode $mode stays strict inside the client flake shell"
    exit 1
  fi
done
echo "ok    both agent hook modes run strict inside the client flake shell"
if [ "$(grep -Fxc '              status=1' "$agents")" != 2 ]; then
  echo "FAIL  both agent mode failures are retained"
  exit 1
fi
echo "ok    both agent mode results affect the job verdict"
grep -Fqx '        client: [claude, codex, gemini, grok, opencode]' "$agents" || { echo "FAIL  agents matrix has exactly five clients"; exit 1; }
if grep -Eq '^[[:space:]]+packaged:' "$agents"; then
  echo "FAIL  hook modes are not a second matrix dimension"
  exit 1
fi
echo "ok    agents has five client jobs, not ten client/mode jobs"
grep -Fqx '          VERSION: ${{ steps.clients.outputs.version }}' "$agents" || { echo "FAIL  summary uses the client version from the shared flake shell"; exit 1; }
echo "ok    summary uses the client version from the shared flake shell"
grep -Fq 'version=%s\n' "$agents" || { echo "FAIL  shared flake shell publishes its client version"; exit 1; }
echo "ok    client version is captured in the shared flake shell"
grep -Fqx '          summarize: false' "$agents" || { echo "FAIL  agents suppress the installer timeline summary"; exit 1; }
grep -Fqx '        name: summary' "$agents" || { echo "FAIL  agents job writes its own summary"; exit 1; }
grep -Fqx '        name: summary' .github/workflows/languages.yml || { echo "FAIL  languages job writes a summary"; exit 1; }
echo "ok    job summaries are the compact tables, not installer timelines"
expect_workflow_line '      - uses: actions/cache@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0' 'check caches the Go build cache'
expect_workflow_line '          path: ~/.cache/go-build' 'Go build cache lives in the default cache dir'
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
