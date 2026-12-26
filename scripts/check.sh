#!/bin/sh
# Decides whether this repository is fine. The agents, the hooks and GitHub all run this file.
cd "$(dirname "$0")/.." || exit 1
git config core.hooksPath >/dev/null || { hooks=$(git rev-parse --git-path hooks) && mkdir -p "$hooks" && cp -p .githooks/* "$hooks/"; }
out=$(mktemp -d) || exit 1
trap 'rm -rf "$out"' EXIT
red=''
step() { echo "== $1"; shift; "$@"; }
tests() { # each prints "ok" for every test that passed. None is as bad as a failed one
  # These four have to exist, the others run when they are there. agents.test.sh needs the five programs
  all=$( (printf '%s\n' verify land stop upkeep; ls *.test.sh | sed 's/\.test\.sh$//') | sort -u | grep -vx agents)
  for t in $all; do
    (perl scripts/limit 240 sh $t.test.sh; echo $? >"$out/$t.code") >"$out/$t" 2>&1 &
  done
  wait
  bad=0
  for t in $all; do
    cat "$out/$t"
    [ "$(cat "$out/$t.code")" = 0 ] && grep -q '^ok' "$out/$t" || { echo "$t.test.sh is red"; bad=1; }
  done
  return $bad
}
keys() {
  found=$(git ls-files -co --exclude-standard -z | xargs -0 perl -ne 'if (/(ghp_|github_pat_|sk-ant-|sk-proj-|AKIA|xox[bp]-)[A-Za-z0-9_-]{16}|-----BEGIN [A-Z ]*PRIVATE KEY( BLOCK)?-----(?!\0)/) { print "$ARGV\n"; close ARGV }')
  [ -z "$found" ] && return 0
  printf '%s\n' "$found"
  echo "Fix: remove the key from tracked/new files; keep real keys in an ignored .env and use fake placeholders in tests."
  return 1
}
names() { # earlier names. The address of the repository may keep its own until it is renamed
  found=$(
    git ls-files -co --exclude-standard | grep -iE '[r]aul|dev[-_ ]?[k]it'
    git ls-files -co --exclude-standard -z | xargs -0 perl -ne 's{github\.com/arnelkujevic/dev[k]it-template(?![\w-])}{}g; print "$ARGV: $_" if /[r]aul|dev[-_ ]?[k]it/i' | grep .
  )
  [ -z "$found" ] && return 0
  printf '%s\n' "$found"
  echo "Fix: replace the old repository name with Leftlane (except the repository URL)."
  return 1
}
syntax() { for f in *.sh scripts/*.sh scripts/agent .githooks/*; do sh -n "$f" || return 1; done; perl -c scripts/limit; }
links() { # files a document points to have to exist
  for f in *.md .agents/*.md; do
    [ -f "$f" ] || continue
    for l in $(grep -oE '\]\([^)#:]+[)#]' "$f" | sed 's/^](//; s/[)#]$//'); do
      [ -e "$(dirname "$f")/$l" ] || [ -e "$l" ] || { echo "$f: $l does not exist. Fix: update or remove the link in $f."; return 1; }
    done
  done
}
step syntax syntax || red="$red syntax"
step "files with a key in them" keys || red="$red keys"
step links links || red="$red links"
step "earlier names" names || red="$red names"
step tests tests || red="$red tests"
[ -z "$red" ] && echo green || { echo "red:$red"; exit 1; }
