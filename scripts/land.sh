#!/bin/sh

usage() {
  cat <<'EOF'
Lands finished pull requests one after another, so you do not have to watch them.

  sh scripts/land.sh 41 42 43

For each: merge the current main into it, run scripts/check.sh, push, wait for the
checks on GitHub, merge. A conflict goes to your agent (scripts/agent), and its answer has
to pass the same checks. AGENT=none leaves conflicts to you. One that is red or needs your
eyes is left alone, and the next one gets its turn. Never force-pushes. Your own checkout is
not touched.
Needs git and a signed-in gh. METHOD=squash or rebase if the repo does not allow merge
commits. A check that hangs is ended after LIMIT=600 seconds, the wait for GitHub after
CHECKS=1800. WAIT=120 gives GitHub more seconds to start its checks.
Exit 0: all of them are merged.
EOF
  exit 2
}

[ $# -gt 0 ] || usage
# Merging is a decision of a person. A request, not a lock: an agent can unset this.
[ -z "$CLAUDECODE$CODEX_THREAD_ID$GEMINI_CLI$OPENCODE" ] || { echo "land.sh merges, so a person starts it, not an agent."; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
export GIT_TERMINAL_PROMPT=0 # a question nobody sees would hang
if [ -n "${LAND_CLI:-}" ]; then
  LAND_CLI=$(sh "$here/resolve-cli.sh" "$LAND_CLI") || exit 2
elif [ -n "${LEFTLANE_CLI:-}" ]; then
  LAND_CLI=$(sh "$here/resolve-cli.sh" "$LEFTLANE_CLI") || exit 2
else
  LAND_CLI=$(sh "$here/resolve-cli.sh")
  cli_status=$?
  [ "$cli_status" = 0 ] || [ "$cli_status" = 1 ] || exit 2
fi
if [ -n "$LAND_CLI" ]; then
  run_limit() { "$LAND_CLI" limit "$@"; }
else
  command -v perl >/dev/null || { echo "perl is missing"; exit 2; }
  run_limit() { perl "$here/limit" "$@"; }
fi
for t in git gh; do command -v $t >/dev/null || { echo "$t is missing"; exit 2; }; done
project=$(git rev-parse --show-toplevel) || exit 2
cd "$project" || exit 2
case ${METHOD:=merge} in merge|squash|rebase) ;; *) echo "METHOD is merge, squash or rebase"; exit 2 ;; esac
main=$(gh repo view --json defaultBranchRef --jq .defaultBranchRef.name) && [ -n "$main" ] || exit 2

tmp=$(mktemp -d) || exit 2
w=$tmp/w
trap 'git -C "$project" worktree remove --force "$w" 2>/dev/null; rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM

left() { echo "left        #$pr: $1"; [ -z "$2" ] || tail -n "${3:-15}" "$2" | sed 's/^/              /'; }
tip() { git ls-remote origin "refs/heads/$main" | cut -f1; }

# Files that hold tests. Set TESTS to a regular expression if the names differ.
tests=${TESTS:-'(^|/)(tests?|__tests__|spec)/|[._-](test|spec)s?[.][a-z]+$|(^|/)test_[^/]*[.][a-z]+$|Tests?[.](cs|fs|vb)$'}

# The agent may edit the files in conflict and nothing else. $why says what went wrong
solve() {
  why=''
  [ "$AGENT" != none ] || return 1
  git -C "$w" add -A; before=$(git -C "$w" write-tree)
  (cd "$w" && run_limit "${SOLVE:-900}" sh "$here/agent" "Merging $main into $branch left conflict markers in: $solved. Resolve them so that both changes keep their meaning. Edit only these files. Do not commit. If the two changes contradict each other, leave the markers and say why.") >"$tmp/agent" 2>&1 </dev/null ||
    { why=", and the agent failed: $(tail -n 1 "$tmp/agent")"; return 1; }
  git -C "$w" add -A
  more=$(git -C "$w" -c core.quotePath=false diff --cached --name-only "$before" | grep -vxFf "$tmp/conflicts" | paste -sd ' ' -)
  [ -z "$more" ] || { why=", and the agent changed more than that: $more"; return 1; }
  while IFS= read -r f; do
    ! grep -qE '^(<<<<<<<|>>>>>>>)' "$w/$f" 2>/dev/null || { why=", and the agent could not solve it: $(tail -n 1 "$tmp/agent")"; return 1; }
  done <"$tmp/conflicts"
  git -C "$w" commit -q --no-edit --no-verify >"$tmp/out" 2>&1 && touch "$tmp/solved"
}

land() {
  rm -f "$tmp/solved"
  gh pr view "$pr" --json state,isDraft,isCrossRepository,reviewDecision,baseRefName,headRefName,headRefOid \
    --jq '[.state, .isDraft, .isCrossRepository, (.reviewDecision | if . == null or . == "" then "NONE" else . end), .baseRefName, .headRefName, .headRefOid] | .[]' >"$tmp/pr" 2>"$tmp/out" ||
    { left "cannot read it" "$tmp/out"; return 1; }
  { read -r state; read -r draft; read -r fork; read -r review; read -r base; read -r branch; read -r head; } <"$tmp/pr"
  [ "$state" = OPEN ] || { left "is $state"; return 1; }
  [ "$draft" = false ] || { left "is a draft"; return 1; }
  [ "$fork" = false ] || { left "comes from a fork, its code would run on your machine"; return 1; }
  [ "$review" != CHANGES_REQUESTED ] || { left "a reviewer asked for changes"; return 1; }
  [ "$base" = "$main" ] || { left "goes into $base, not $main"; return 1; }

  git fetch -q origin "+refs/heads/$main:refs/remotes/origin/$main" "+refs/heads/$branch:refs/remotes/origin/$branch" 2>"$tmp/out" ||
    { left "cannot fetch" "$tmp/out"; return 1; }
  [ "$(git rev-parse "refs/remotes/origin/$branch")" = "$head" ] || { left "changed just now, run again"; return 1; }
  onto=$(git rev-parse "refs/remotes/origin/$main")
  # What decides whether a change passes must not come in unseen
  locks=$(git diff --name-only "$onto...$head" -- scripts/check.sh scripts/try.sh scripts/stop.sh scripts/limit scripts/agent scripts/land.sh scripts/upkeep.sh opencode.json AGENTS.md CLAUDE.md CODEOWNERS docs/CODEOWNERS REVIEW.md scripts/policy.json scripts/render-policy.sh .github .githooks .agents .claude .codex .gemini | paste -sd ' ' -)
  [ -z "$locks" ] || { left "changes what decides what passes, read it and merge it yourself: $locks"; return 1; }

  # Making a test go away is the easiest way to make a check green
  git -c core.quotePath=false diff --name-status "$onto...$head" >"$tmp/files"
  # Deleted, turned into a link, moved out of the tests, switched off with an ending such as .bak, or emptied
  gone=$({
    tests=$tests awk -F'\t' '$2 ~ ENVIRON["tests"] && (/^[DT]/ || /^R/ && ($3 !~ ENVIRON["tests"] || $3 ~ /(\.(bak|old|orig|off|disabled|skip|tmp|txt|md)|~)$/)) { print $2 }' "$tmp/files"
    tests=$tests awk -F'\t' '/^M/ && $2 ~ ENVIRON["tests"] && $2 !~ /__init__\.py$/ { print $2 }' "$tmp/files" |
      while IFS= read -r f; do git cat-file -p "$head:$f" | grep -q '[^[:space:]]' || echo "$f"; done
  } | paste -sd ' ' -)
  [ -z "$gone" ] || { left "takes tests away, read it and merge it yourself: $gone"; return 1; }
  changed=$(tests=$tests awk -F'\t' '/^[MR]/ && $2 ~ ENVIRON["tests"] { print $NF }' "$tmp/files" | paste -sd ' ' -)

  # One worktree for all, so the second build does not start from zero
  if [ -d "$w" ]; then git -C "$w" checkout -q -f --detach "$head" && git -C "$w" clean -qfd
  else git worktree add -q --detach "$w" "$head"; fi >"$tmp/out" 2>&1 || { left "cannot check it out" "$tmp/out"; return 1; }
  solved=''
  if ! git -C "$w" merge -q --no-edit "$onto" >"$tmp/out" 2>&1; then
    git -C "$w" -c core.quotePath=false diff --name-only --diff-filter=U >"$tmp/conflicts"
    solved=$(paste -sd ' ' "$tmp/conflicts")
    if [ -z "$solved" ]; then left "cannot merge $main into it" "$tmp/out"; elif solve; then :; else left "conflicts with $main in $solved$why"; fi
    [ -f "$tmp/solved" ] || { git -C "$w" merge --abort 2>/dev/null; return 1; }
  fi
  [ ! -f "$w/.worktreeinclude" ] ||
    git ls-files --others --ignored --exclude-from="$w/.worktreeinclude" | while IFS= read -r f; do
      mkdir -p "$w/$(dirname "$f")"; cp -p "$f" "$w/$f"
    done
  new=$(git -C "$w" rev-parse HEAD)
  (cd "$w" && run_limit "${LIMIT:-600}" sh scripts/check.sh) >"$tmp/out" 2>&1 </dev/null
  case $? in
  0) ;;
  124) left "scripts/check.sh did not finish in ${LIMIT:-600} seconds" "$tmp/out"; return 1 ;;
  *) left "scripts/check.sh is red together with $main" "$tmp/out"; return 1 ;;
  esac
  [ "$new" = "$head" ] || git -C "$w" push -q origin "$new:refs/heads/$branch" >"$tmp/out" 2>&1 ||
    { left "cannot push" "$tmp/out"; return 1; }

  # GitHub needs a moment before the checks of a new commit show up
  waited=0
  until [ "$(gh pr view "$pr" --json headRefOid,statusCheckRollup --jq "select(.headRefOid == \"$new\") | .statusCheckRollup | length" 2>/dev/null || echo 0)" -gt 0 ] 2>/dev/null; do
    [ $waited -lt "${WAIT:-60}" ] || { left "no check started on GitHub"; return 1; }
    sleep 5; waited=$((waited + 5))
  done
  run_limit "${CHECKS:-1800}" gh pr checks "$pr" --watch --fail-fast >"$tmp/out" 2>&1 </dev/null
  case $? in
  0) ;;
  124) left "the checks on GitHub did not finish in ${CHECKS:-1800} seconds"; return 1 ;;
  *) left "a check on GitHub is red" "$tmp/out"; return 1 ;;
  esac
  [ "$(tip)" = "$onto" ] || { left "$main moved in the meantime, run again"; return 1; }
  if [ -n "${LAND_CLI:-}" ]; then
    gh pr view "$pr" --json number,url,state,isDraft,isCrossRepository,reviewDecision,baseRefName,headRefName,headRefOid,statusCheckRollup >"$tmp/pr-final" 2>"$tmp/out" ||
      { left "cannot re-read PR before merge" "$tmp/out"; return 1; }
    "$LAND_CLI" land validate --base "$main" --head "$new" --required-check "${REQUIRED_CHECK:-check}" ${REQUIRE_APPROVAL:+--require-approval} <"$tmp/pr-final" >"$tmp/out" 2>&1 ||
      { left "final check refused merge" "$tmp/out"; return 1; }
  fi
  gh pr merge "$pr" "--$METHOD" --match-head-commit "$new" >"$tmp/out" 2>&1 || { left "GitHub refused the merge" "$tmp/out"; return 1; }
  echo "merged      #$pr${solved:+, the agent solved a conflict, have a look: $solved}${changed:+, changed existing tests, have a look: $changed}"
}

base=$(tip)
if [ -n "$base" ]; then
  state=$(gh api "repos/{owner}/{repo}/commits/$base/check-runs?check_name=check" --jq '(.check_runs | max_by(.id) | .conclusion?) // ""') || { echo "cannot read on GitHub if $main is green"; exit 1; }
  case $state in # cancelled is not red, a newer push does that
  failure|timed_out|action_required|startup_failure) echo "$main is red on GitHub, fix that first"; exit 1 ;;
  esac
fi

bad=0
for pr; do
  case $pr in ''|*[!0-9]*) echo "not a number: $pr"; bad=$((bad + 1)); continue ;; esac
  land || bad=$((bad + 1))
done
echo; echo "$(($# - bad)) merged, $bad left"
[ $bad = 0 ]
