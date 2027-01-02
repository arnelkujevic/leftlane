#!/bin/sh
# Decides whether this repository is fine. The agents, the hooks and GitHub all run this file.
cd "$(dirname "$0")/.." || exit 1
if [ -f go.mod ] && [ -n "$LEFTLANE_GATE_ACTIVE" ]; then echo "recursive kit check refused" >&2; exit 1; fi
if [ ! -f go.mod ] && [ -f scripts/policy.json ]; then echo "Fix: restore the kit go.mod." >&2; exit 1; fi
git config core.hooksPath >/dev/null || { hooks=$(git rev-parse --git-path hooks) && mkdir -p "$hooks" && cp -p .githooks/* "$hooks/"; }
out=$(mktemp -d) || exit 1
trap 'rm -rf "$out"' EXIT
tdir=${LEFTLANE_TIMINGS:-}
if [ -n "$tdir" ]; then
  [ -d "$tdir" ] && [ ! -L "$tdir" ] || { echo "LEFTLANE_TIMINGS must be an existing directory" >&2; exit 2; }
  tdir=$(cd "$tdir" && pwd) || exit 2
  printf 'step\tstart_s\tend_s\telapsed_s\texit_code\tcalls\n' >"$tdir/steps.tsv" || exit 2
  printf 'suite\tstart_s\tend_s\telapsed_s\texit_code\tok_count\tcalls\n' >"$tdir/suites.tsv" || exit 2
fi
now_s() { perl -MTime::HiRes=time -e 'printf "%.3f\n", time()'; }
elapsed_s() { perl -e 'printf "%.3f", $ARGV[1] - $ARGV[0]' "$1" "$2"; }
red=''
step() {
  echo "== $1"
  tlabel=$1; shift
  if [ -z "$tdir" ]; then "$@"; return; fi
  ts=$(now_s); "$@"; trc=$?; te=$(now_s)
  printf '%s\t%s\t%s\t%s\t%s\t1\n' "$tlabel" "$ts" "$te" "$(elapsed_s "$ts" "$te")" "$trc" >>"$tdir/steps.tsv"
  return "$trc"
}
tests() { # each prints "ok" for every test that passed. None is as bad as a failed one
  if [ -f go.mod ]; then
    [ -x "$out/leftlane" ] || { echo "Fix: build the kit CLI before running suites."; return 1; }
    current=$(source_id) || return 1
    LEFTLANE_GATE_ACTIVE=1 LEFTLANE_TIMINGS="$tdir" "$out/leftlane" check "$current"
    return
  fi
  # The standalone fixture has no kit, compiler or policy file.
  # These five have to exist, the others run when they are there. tests/agents.test.sh needs the five programs
  all=$( (printf '%s\n' verify land stop upkeep policy; ls tests/*.test.sh 2>/dev/null | sed 's|^tests/||; s/\.test\.sh$//') | sort -u | grep -vx agents)
  for t in $all; do
    (
      if [ "$t" = verify ] && [ -n "$tdir" ]; then export LEFTLANE_TIMINGS="$tdir"; else unset LEFTLANE_TIMINGS; fi
      [ -z "$tdir" ] || now_s >"$out/$t.start"
      perl scripts/limit 240 sh "tests/$t.test.sh"
      rc=$?
      echo "$rc" >"$out/$t.code"
      [ -z "$tdir" ] || now_s >"$out/$t.end"
    ) >"$out/$t" 2>&1 &
  done
  wait
  bad=0
  for t in $all; do
    cat "$out/$t"
    rc=$(cat "$out/$t.code")
    if [ -n "$tdir" ]; then
      okc=$(grep -c '^ok' "$out/$t" || true)
      ts=$(cat "$out/$t.start"); te=$(cat "$out/$t.end")
      printf '%s\t%s\t%s\t%s\t%s\t%s\t1\n' "$t" "$ts" "$te" "$(elapsed_s "$ts" "$te")" "$rc" "$okc" >>"$tdir/suites.tsv"
    fi
    [ "$rc" = 0 ] && grep -q '^ok' "$out/$t" || { echo "$t.test.sh is red"; bad=1; }
  done
  return $bad
}
keys() {
  found=$(git ls-files -co --exclude-standard -z | xargs -0 perl -ne 'if (/(gh[opsur]_|github_pat_|sk-ant-|sk-proj-|AKIA|xox[bp]-)[A-Za-z0-9_-]{16}|-----BEGIN [A-Z ]*PRIVATE KEY( BLOCK)?-----(?!\0)/) { print "$ARGV\n"; close ARGV }')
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
syntax() {
  for f in *.sh scripts/*.sh scripts/agent .githooks/* tests/*.sh tests/isolation-runner tests/mock-gh; do
    [ -f "$f" ] || continue
    sh -n "$f" || return 1
  done
  perl -c scripts/limit
}
links() {
  for f in *.md docs/*.md .github/*.md .agents/*.md; do
    [ -f "$f" ] || continue
    for l in $(grep -oE '\]\([^)#:]+[)#]' "$f" | sed 's/^](//; s/[)#]$//'); do
      [ -e "$(dirname "$f")/$l" ] || [ -e "$l" ] || { echo "$f: $l does not exist. Fix: update or remove the link in $f."; return 1; }
    done
  done
}
portable() {
  files=''
  for f in *.sh scripts/*.sh scripts/agent .githooks/* tests/*.sh tests/isolation-runner tests/mock-gh; do
    [ -f "$f" ] && files="$files $f"
  done
  [ -z "$files" ] && return 0
  # shellcheck disable=SC2086
  found=$(perl -ne 'print "$ARGV:$.: $_" if !/^\s*#/ && (/\b(sed\s+-i|grep\s+-[a-zA-Z]*P|readlink\s+-f|stat\s+-c|date\s+-d|xargs\s+-[a-zA-Z]*r)\b|^\s*\[\[|^\s*local\s+/); close ARGV if eof' $files)
  [ -z "$found" ] && return 0
  printf '%s\n' "$found"
  echo "Fix: replace GNU-only flags and bashisms with POSIX sh or perl."
  return 1
}
templates() {
  files=''
  for f in scripts/limit scripts/stop.sh scripts/agent scripts/land.sh scripts/upkeep.sh .githooks/* .agents/*.md \
    .github/PULL_REQUEST_TEMPLATE.md .github/ISSUE_TEMPLATE/task.yml .github/ISSUE_TEMPLATE/bug.yml .github/ISSUE_TEMPLATE/epic.yml \
    .github/workflows/copilot-setup-steps.yml .github/agents/maintainer.agent.md .github/copilot-instructions.md \
    .claude/settings.json .codex/config.toml .codex/hooks.json .codex/rules/* .gemini/settings.json opencode.json; do
    [ -f "$f" ] && files="$files $f"
  done
  [ -z "$files" ] && return 0
  # shellcheck disable=SC2086
  found=$(perl -ne '
    my $hook = $ARGV eq ".githooks/pre-push" && /^exec \.\/leftlane hook pre-push "\$1"$/;
    $hook ||= $ARGV =~ m{^\.(?:claude/settings|codex/hooks|gemini/settings)\.json$} && /^\s*"command":\s*"\.\/leftlane hook stop",?$/;
    print "$ARGV:$.: $_" if !$hook && /leftlane|arnelkujevic|verify\.sh/i; close ARGV if eof' $files)
  [ -z "$found" ] && return 0
  printf '%s\n' "$found"
  echo "Fix: remove repository-specific names from files copied into other projects."
  return 1
}
parity() {
  if [ -f .claude/settings.json ] && [ -f opencode.json ]; then
    if ! miss=$(jq -ner --slurpfile want .claude/settings.json --slurpfile have opencode.json '
      select(($want | length) == 1 and ($have | length) == 1) |
      $have[0].permission.bash as $rules | $want[0].permissions.deny |
      select(type == "array" and ($rules | type) == "object") |
      map(select(startswith("Bash(")) | ltrimstr("Bash(") | rtrimstr(")") |
          select($rules[.] != "deny")) | join("\n")'); then
      echo "Fix: check .claude/settings.json permissions.deny and opencode.json permission.bash."
      return 1
    fi
    if [ -n "$miss" ]; then
      printf 'Missing in opencode.json:\n%s\n' "$miss"
      echo "Fix: mirror every Claude Bash(...) deny rule as \"deny\" in opencode.json."
      return 1
    fi
  fi
}
external_refs() {
  files=''
  for f in AGENTS.md docs/architecture.md docs/ecosystem.md docs/operate.md docs/setup.md docs/upgrade.md .agents/*.md; do
    [ -f "$f" ] && files="$files $f"
  done
  [ -z "$files" ] && return 0
  # shellcheck disable=SC2086
  found=$(perl -ne 'while (m{(https?://[^\s\)>"]+)}g) { my $u = $1; print "$ARGV:$.: $u\n" unless $u =~ m{^https?://github\.com/arnelkujevic/leftlane(?:/|$)} } close ARGV if eof' $files)
  [ -z "$found" ] && return 0
  printf '%s\n' "$found"
  echo "Fix: remove external URLs from agent-facing and ecosystem docs."
  return 1
}
source_id() {
  revision=$(git rev-parse HEAD) || return 1
  perl -MDigest::SHA -MFile::Find -e '
    my $sha = Digest::SHA->new(256);
    $sha->add(shift);
    my @files = ("go.mod", "VERSION");
    push @files, "go.sum" if -f "go.sum";
    find({no_chdir => 1, wanted => sub { push @files, $_ if /\.go$/ }}, "cmd", "internal");
    for (sort @files) {
      open my $f, "<", $_ or die "$_: $!";
      $sha->add($_, "\0")->addfile($f);
    }
    print $sha->hexdigest;
  ' "$revision"
}
go_cli() {
  [ -f go.mod ] || return 0
  command -v go >/dev/null || { echo "Fix: install Go to run Leftlane's own CLI tests and build."; return 1; }
  stamp=$(source_id) || return 1
  go_result=0
  GOPROXY=off go test ./... || go_result=1
  GOPROXY=off CGO_ENABLED=0 go build -trimpath -ldflags "-X github.com/arnelkujevic/leftlane/internal/check.SourceID=$stamp" -o "$out/leftlane" ./cmd/leftlane || return 1
  want=$(cat VERSION) || return 1
  got=$(cd "$out" && ./leftlane version) || return 1
  [ "$got" = "$want" ] || { echo "leftlane version printed '$got', expected '$want'"; return 1; }
  mkdir -p "$out/go-probe" || return 1
  if (cd "$out/go-probe" && ../leftlane bogus >/dev/null 2>"$out/go-err"); then
    echo "leftlane bogus exited 0"; return 1
  fi
  grep -q 'usage:' "$out/go-err" || { echo "leftlane bogus did not print usage"; return 1; }
  [ -z "$(ls -A "$out/go-probe")" ] || { echo "leftlane bogus created side effects"; return 1; }
  return "$go_result"
}
step syntax syntax || red="$red syntax"
step "files with a key in them" keys || red="$red keys"
step links links || red="$red links"
step "earlier names" names || red="$red names"
step portability portable || red="$red portable"
step templates templates || red="$red templates"
step parity parity || red="$red parity"
step "external references" external_refs || red="$red external_refs"
step go go_cli || red="$red go"
step tests tests || red="$red tests"
[ -z "$red" ] && echo green || { echo "red:$red"; exit 1; }
