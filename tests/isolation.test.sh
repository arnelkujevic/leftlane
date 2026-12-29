#!/bin/sh
set -eu
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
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
REVIEW_AGENT="$tmp/missing"
expect unavailable unverified 2
