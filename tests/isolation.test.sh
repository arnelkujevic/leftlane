#!/bin/sh
set -eu
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
go build -trimpath -o "$tmp/leftlane" ./cmd/leftlane
unset AGENT REVIEW_ISOLATION AGENT_BUDGET_SECONDS STRICT_PATHS DRY LIMIT CHECK_LIMIT TESTS
export REVIEW_AGENT="$tmp/runner"
cp tests/isolation-runner "$REVIEW_AGENT"
chmod +x "$REVIEW_AGENT"
export ENDPOINT="$tmp/endpoint"
echo reachable >"$ENDPOINT"
expect() {
  code=0
  result=$(MODE=$1 sh scripts/upkeep.sh review-preflight) || code=$?
  [ "$result" = "$2" ] && [ "$code" = "$3" ] || { echo "$1 got $result ($code)"; exit 1; }
  echo "ok isolation $1 reports $result"
}
expect restricted pass 0
for probe in private write connect; do expect "$probe" fail 1; done
for probe in private write connect; do expect "unknown-$probe" unverified 2; done
expect noop fail 1
expect newline fail 1
expect marker fail 1
expect delete fail 1
expect broken unverified 2
expect offline unverified 2
MODE_TMP="$tmp/hang.t"
if "$tmp/leftlane" limit 15 env MODE=hang sh scripts/upkeep.sh review-preflight >"$MODE_TMP" 2>&1; then
  echo "hang passed unexpectedly"; exit 1
else
  code=$?
  result=$(cat "$MODE_TMP")
  [ "$result" = unverified ] && [ "$code" = 2 ] || { echo "hang got $result ($code)"; exit 1; }
  echo "ok isolation hang reports unverified"
fi
REVIEW_AGENT="relative-runner"
expect relative unverified 2
REVIEW_AGENT="$tmp/missing"
expect unavailable unverified 2
if [ -n "${LIVE_REVIEW_AGENT:-}" ]; then
  case $LIVE_REVIEW_AGENT in /*) ;; *) echo "LIVE_REVIEW_AGENT must be an absolute path" >&2; exit 2 ;; esac
  if REVIEW_AGENT="$LIVE_REVIEW_AGENT" sh scripts/upkeep.sh review-preflight; then
    echo "ok live isolation evidence passed"
  else
    echo "live isolation evidence did not pass"; exit 1
  fi
else
  echo "offline only: live reviewer isolation remains open (set LIVE_REVIEW_AGENT=/abs/path to run)"
fi
