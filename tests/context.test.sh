#!/bin/sh
unset LOOK_OUT LOOK_DO FIX_DO
# Shows what stands in each request that scripts/upkeep.sh sends for a small ticket, and goes red
# if more gets in.
#
#   sh tests/context.test.sh
#   sh tests/context.test.sh --decision snapshot|policy|gate [full-commit-id]
#   sh tests/context.test.sh --goals
#   sh tests/context.test.sh --experiment SUITE BEFORE1 AFTER1 BEFORE2 AFTER2 BEFORE3 AFTER3 ...
# Before changing the design, run the cited proof with one planted failure. For timing,
# use matching warm runs of the same offline fixture and report build time separately.
#
# GitHub is the stand-in from upkeep.test.sh, and the agent only writes down what it gets. What a
# real agent loads by itself, such as AGENTS.md, comes on top and is not counted.
here=$(cd "$(dirname "$0")/.." && pwd)
if [ -n "$1" ] && [ -x "$1" ]; then export UPKEEP_CLI=$1; shift; fi
# Check the cited change against local history. A shallow checkout can still run the normal suite.
decision() {
  case $1 in
    snapshot) rev=c6a439e363b9304e4cb862137a8be4722e047a17
      reason='Keep the prior manifest if Git returns fewer hashes than paths.'
      proof=tests/upgrade.test.sh ;;
    policy) rev=2f4479fc6603d19d6a36b5cac25032de558a643e
      reason='Check every consumer. Matching stop and upkeep patterns can hide a stale land list.'
      proof=internal/policy/policy_test.go ;;
    gate) rev=d496f981bbbb16ab49dcc69f5e6c18f11eae239e
      reason='Compare successful runs with equal coverage. An empty suite can finish early.'
      proof=tests/stop.test.sh ;;
    *) echo 'choose snapshot, policy or gate' >&2; return 2 ;;
  esac
  [ "${2-$rev}" = "$rev" ] || { echo "wrong citation for $1" >&2; return 1; }
  git -C "$here" merge-base --is-ancestor "$rev" HEAD 2>/dev/null &&
    git -C "$here" diff-tree --no-commit-id --name-only -r "$rev" -- "$proof" | grep -Fxq "$proof" &&
    [ -s "$here/$proof" ] || { echo "unknown: need local history and $proof for $rev" >&2; return 1; }
  printf '%s %s\n%s\nProof: sh %s\n' "$1" "$rev" "$reason" "$proof"
}

# Each pair comes from two independent LEFTLANE_TIMINGS directories for the same fixture.
experiment() {
  perl - "$@" <<'PERL'
use strict;
use warnings;
my $suite = shift;
sub unknown { print "unknown: $_[0]\n"; exit 1 }
@ARGV >= 6 && @ARGV % 2 == 0 or unknown("need at least three before/after pairs");
my (%seen, $count);
sub sample {
    my ($dir) = @_;
    open my $f, '<', "$dir/suites.tsv" or unknown("missing suites.tsv");
    my ($dev, $ino) = stat $f;
    !$seen{"$dev:$ino"}++ or unknown("reused measurement");
    my $header = <$f> // '';
    $header eq "suite\tstart_s\tend_s\telapsed_s\texit_code\tok_count\tcalls\n" or unknown("bad header");
    my $time;
    while (<$f>) {
        chomp;
        my @row = split /\t/, $_, -1;
        next unless $row[0] eq $suite;
        !defined $time && @row == 7 && $row[4] eq '0'
            && $row[5] =~ /^[1-9]\d*$/ && $row[6] eq '1' or unknown("invalid or failed $suite run");
        for (@row[1..3]) { /^\d+(?:\.\d+)?$/ or unknown("invalid time") }
        abs($row[2] - $row[1] - $row[3]) < 0.0005 or unknown("inconsistent time");
        $count //= $row[5];
        $row[5] == $count or unknown("different assertion counts");
        $time = $row[3];
    }
    defined $time or unknown("missing $suite run");
    return $time;
}
sub median {
    my @v = sort { $a <=> $b } @_;
    return ($v[int($#v/2)] + $v[int(@v/2)]) / 2;
}
my (@base, @candidate, @delta);
while (@ARGV) {
    push @base, sample(shift @ARGV);
    push @candidate, sample(shift @ARGV);
    push @delta, $candidate[-1] - $base[-1];
}
printf "%s pairs=%d median_s before=%.4f after=%.4f paired_delta=%+.4f\n",
    $suite, scalar @delta, median(@base), median(@candidate), median(@delta);
PERL
}

case $1 in
  --decision) [ $# = 2 ] || [ $# = 3 ] || exit 2; shift; decision "$@"; exit $? ;;
  --goals)
    [ $# = 1 ] && cd "$here" || exit 2
    echo 'Status checks file presence only. Run the listed proofs to test these limits.'
    GOPROXY=off go run ./cmd/leftlane goals || exit 1
    cat <<'G'
Subsystem       Metric                                 Baseline    Fail when
snapshot        changed manifests after hash faults    0           >0
policy          stale kit copies after regeneration     0           >0
gate            red, empty or timed-out suites accepted 0           >0
stop-push-limit consecutive failures before breaker     3           !=3
upkeep-context  repeated long-line bytes per request    0           >0
G
    exit 0 ;;
  --experiment) [ $# -ge 2 ] || exit 2; shift; experiment "$@"; exit $? ;;
  '') ;;
  *) echo 'use --decision, --goals or --experiment' >&2; exit 2 ;;
esac

tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
unset DRY LIMIT CHECK_LIMIT TESTS AGENT REVIEW_AGENT REVIEW_ISOLATION AGENT_BUDGET_SECONDS STRICT_PATHS
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "WRONG $1"; bad=1; fi; }
# Exercise the opt-in commands without running a nested gate or fetching history.
recipe() { sh "$here/tests/context.test.sh" "$@"; }
want "an invented citation fails even with a real proof file" '! recipe --decision snapshot 0000000000000000000000000000000000000000 >"$tmp/out" 2>&1 && grep -q "wrong citation" "$tmp/out"'
if [ "$(git -C "$here" rev-parse --is-shallow-repository)" = false ]; then
  for topic in snapshot policy gate; do
    want "$topic cites a commit that changed the proof" 'recipe --decision "$topic"'
  done
else
  echo "unknown: decision history in shallow checkout"
fi
want "goals separate file presence from results and name all five thresholds" 'recipe --goals >"$tmp/goals" &&
  grep -q "file presence only" "$tmp/goals" && grep -q "live_token_usage.*unknown" "$tmp/goals" &&
  [ "$(grep -Ec "^(snapshot|policy|gate|stop-push-limit|upkeep-context) +.*(>0|!=3)$" "$tmp/goals")" = 5 ]'

timing() {
  mkdir -p "$tmp/$1"
  printf 'suite\tstart_s\tend_s\telapsed_s\texit_code\tok_count\tcalls\npolicy\t0\t%s\t%s\t%s\t%s\t1\n' "$2" "$2" "${3:-0}" "${4:-4}" >"$tmp/$1/suites.tsv"
}
timing a 3; timing b 2; timing c 5; timing d 4; timing e 4; timing f 9
compare() { recipe --experiment policy "$tmp/a" "$tmp/b" "$tmp/c" "$tmp/d" "$@" >"$tmp/result"; }
unknown() { ! compare "$@" && grep -q '^unknown:' "$tmp/result"; }
want "two pairs leave speed unknown" 'unknown'
want "a repeated pair is not another observation" 'unknown "$tmp/a" "$tmp/b"'
want "a missing observation leaves speed unknown" 'unknown "$tmp/e" "$tmp/missing"'
want "one outlier does not decide the paired median" 'compare "$tmp/e" "$tmp/f" && grep -Fq "before=4.0000 after=4.0000 paired_delta=-1.0000" "$tmp/result"'
perl -pi -e 's/^policy\t0/policy\t8/' "$tmp/f/suites.tsv"
want "inconsistent elapsed time leaves speed unknown" 'unknown "$tmp/e" "$tmp/f"'
timing f 1 1
want "a failed run cannot establish a speedup" 'unknown "$tmp/e" "$tmp/f"'
timing f 1 0 3
want "fewer assertions cannot establish a speedup" 'unknown "$tmp/e" "$tmp/f"'

mkdir "$tmp/bin" "$tmp/part"
cp -p "$here/tests/mock-gh" "$tmp/bin/gh"
# The first review finds one thing, the second another one, the third nothing
cat >"$tmp/bin/agent" <<'A'
#!/bin/sh
n=$(($(ls "$HUB" | grep -c '^input\.') + 1))
printf '%s' "$1" >"$HUB/input.$n"
review() { printf '%s\n' "$1" | tee "$HUB/review.$n"; }
case $n in
1) echo x >fee ;;
2) review '{"findings":[{"severity":"important","message":"Important: the first thing is wrong"}]}' ;;
4) review '{"findings":[{"severity":"important","message":"Important: the second thing is wrong"}]}' ;;
6) review '{"findings":[]}' ;;
*) echo "$n" >>fee ;;
esac

A
chmod +x "$tmp"/bin/*
part=$tmp/part
cp "$here/.agents/ticket.md" "$part/ticket.md"; cp "$here/.agents/review.md" "$part/review.md"
printf 'Fee is wrong\nMake it five.\n\n### Done when\n- The fee is five\n\n### Do not touch\n- `rates.txt`\n' >"$tmp/issue"
tail -n +2 "$tmp/issue" >"$part/ticket"; echo "Use whole cents" >"$part/comment"
echo "Important: the first thing is wrong" >"$part/finding-1"; echo "Important: the second thing is wrong" >"$part/finding-2"

# project <name>: a repository with the scripts from here. The rest of it can be changed before start <name>
project() {
  p=$tmp/$1; mkdir -p "$p/hub/issues"
  git init -q --bare -b main "$p/remote.git"; git clone -q "$p/remote.git" "$p/p" 2>/dev/null
  (cd "$p/p" && git checkout -q -B main && mkdir scripts && cp -R "$here/.agents" . && cp -p "$here"/scripts/* scripts/ &&
    rm -f scripts/try.sh && echo true >scripts/check.sh)
  cp "$tmp/issue" "$p/hub/issues/1"; echo '{"comments":[{"author":{"login":"me"},"body":"Use whole cents"}]}' >"$p/hub/issues/1.comments"
}
start() {
  (cd "$tmp/$1/p" && git add . && git commit -qm base && git push -q origin main && git remote set-head origin -a >/dev/null &&
    HUB=$tmp/$1/hub AGENT=$tmp/bin/agent PATH=$tmp/bin:$PATH sh scripts/upkeep.sh ticket 1) >"$tmp/$1/out" 2>&1 || { cat "$tmp/$1/out"; bad=1; }
  if grep -q 'invalid JSON verdict' "$tmp/$1/out"; then
    for response in "$tmp/$1/hub"/review.*; do [ ! -f "$response" ] || { echo "review response:"; cat "$response"; }; done
  fi
}
# One line for each request: its bytes, the known parts in it, and the bytes of everything else
parts() {
  n=0
  for who in writer review repair review repair review; do
    n=$((n + 1)); [ -f "$tmp/$1/hub/input.$n" ] || continue
    N=$n WHO=$who perl -0777 -e '
      my $in = do { open my $f, "<", shift or die; <$f> };
      my ($all, @known) = length $in;
      for (@ARGV) {
        my $p = do { open my $f, "<", $_ or die; <$f> }; $p =~ s/\s+\z//;
        my $times = $in =~ s/\Q$p\E//g or next;
        push @known, (m{([^/]+)$})[0] . ($times > 1 ? " x$times" : "") . " " . $times * length $p;
      }
      printf "%s %-7s %5d bytes: %s, rest %d\n", $ENV{N}, $ENV{WHO}, $all, join(", ", @known), length $in;
    ' "$tmp/$1/hub/input.$n" "$part/ticket.md" "$part/review.md" "$part/ticket" "$part/comment" "$part/finding-1" "$part/finding-2"
  done
}
names() { parts "$1" | perl -pe 's/ +\d+ bytes://; s/,? rest \d+$//; s/ \d+(?=,|$)//g; s/ +/ /g'; }
bytes() { for f in "$tmp/$1"/hub/input.*; do wc -c <"$f" | tr -d ' '; done | paste -sd , -; }
# Bytes of lines that stand in the same request more than once. Short ones, such as headings, do not count
twice() { for f in "$tmp/$1"/hub/input.*; do perl -ne 'chomp; $n += length if length >= 20 && $seen{$_}++; END { print $n + 0, "\n" }' "$f"; done | paste -sd , -; }

# File sizes are separate from prompt delivery. A client may open other files.
echo "Context sources at $(git -C "$here" rev-parse HEAD)"
(cd "$here" && echo "Default instructions (bytes)" && wc -c AGENTS.md &&
  echo "Job instructions (bytes)" && wc -c .agents/*.md &&
  echo "Optional references (bytes)" && wc -c README.md docs/architecture.md) || exit 1
echo "Client file reads: unknown"
project plain; start plain
parts plain
echo "Said twice in the same request, bytes: $(twice plain)"
cat >"$tmp/expected" <<'E'
1 writer ticket.md, ticket, comment
2 review review.md, ticket, comment
3 repair finding-1
4 review review.md, ticket, comment, finding-1
5 repair finding-2
6 review review.md, ticket, comment, finding-2
E
# The last review may get the first finding too, or not: it was repaired before
names plain | sed '6s/finding-1, //' >"$tmp/names"; diff "$tmp/expected" "$tmp/names"
want "each request has its instructions, the ticket and the findings that it needs, once" 'cmp -s "$tmp/expected" "$tmp/names"'
rest() { parts "$1" | awk '$NF > (/writer/ ? 150 : /review/ ? 300 : 250) {bad = 1} END {exit bad}'; }
want "besides those only a little: the title, the commits, the time and what to do" 'rest plain'
want "nothing stands in a request twice" '[ "$(twice plain)" = 0,0,0,0,0,0 ]'

# The same project with a lot to read in it
notes() { mkdir -p "$1/notes"; perl -e 'print "What we once talked about, see the notes.\n" x 5000' >"$1/notes/old.md"
  perl -e 'print "# Guide\n"; for (1..80) { print "\n## Section $_\n\n", "Advice number $_. " x 40, "\n" }' >"$1/GUIDE.md"
  mkdir -p "$1/docs"; for f in README SETUP TEAM SNIPPETS CONTRIBUTING docs/guide .agents/guide; do cp "$1/GUIDE.md" "$1/$f.md"; done; }
project notes; notes "$tmp/notes/p"; start notes
for fixture in plain notes; do
  wc -c "$tmp/$fixture"/hub/input.* | awk -v f="$fixture" 'END {print f, "delivered bytes:", $1}'
done
echo "Bytes without notes and a guide: $(bytes plain). With $(cat "$tmp/notes/p/GUIDE.md" "$tmp/notes/p/notes/old.md" | wc -c | tr -d ' ') bytes of them: $(bytes notes)"
want "notes and a large guide in the project do not change a request" '[ "$(bytes plain)" = "$(bytes notes)" ]'

# What every request pays for stays short. A longer text there has to be worth it each time
long() { for f in "$1"/.agents/*.md "$1/AGENTS.md" "$1/CLAUDE.md"; do [ ! -f "$f" ] || [ "$(wc -c <"$f")" -le 3000 ] || echo "$f"; done; }
long "$here"
want "AGENTS.md, CLAUDE.md and each file in .agents have at most 3000 bytes" '[ -z "$(long "$here")" ]'

# A mention such as @GUIDE.md makes some agents load the whole file in every session, also inside a sentence
imports() {
  for f in AGENTS.md CLAUDE.md; do
    [ ! -f "$1/$f" ] || (cd "$1" && F=$f perl -ne '
      if (/^\s*(```|~~~)/) { $code = !$code; next } next if $code; s/`[^`]*`//g;
      while (/(?:^|[\s(])@([\w.~\/-]*[\w\/])/g) { my $p = $1; $p =~ s{^~/}{$ENV{HOME}/}; print "$ENV{F}: \@$1\n" if -e $p && "$ENV{F} $1" ne "CLAUDE.md AGENTS.md" }' "$f")
  done
}
imports "$here"
want "AGENTS.md and CLAUDE.md load no other file" '[ -z "$(imports "$here")" ]'

# Each of these has to be noticed
g=$tmp/notes/p
planted() { # <name> <perl for scripts/upkeep.sh>
  project "$1"; notes "$tmp/$1/p"; perl -pi -e "$2" "$tmp/$1/p/scripts/upkeep.sh"
  ! cmp -s "$tmp/$1/p/scripts/upkeep.sh" "$here/scripts/upkeep.sh" || { echo "WRONG $1: nothing was planted"; bad=1; }
  start "$1"
}
planted files 's/^(prompt=.*"\.agents\/\$job\.md")\)/$1 README.md)/'
want "noticed: upkeep.sh also sends README.md" '[ "$(bytes plain)" != "$(bytes files)" ] && ! rest files'
planted text 's/^( +look="\$review)$/$1 . " x" x 250 . "\n"/e'
want "noticed: 500 more bytes in each review" '! rest text'
project double; cat "$here/.agents/review.md" >>"$tmp/double/p/.agents/review.md"; start double
want "noticed: instructions that stand there twice" '[ "$(twice double)" != 0,0,0,0,0,0 ] && names double | grep -q "review.md x2"'
planted hint 's/^(You have \$time_left, then you are stopped\.)/Read every file in docs and GUIDE.md before you start, and all the notes in it as well. $1/'
want "noticed: one more sentence for the writer" '! rest hint'
want "noticed: a guide in .agents" '[ "$(long "$g")" = "$g/.agents/guide.md" ]'
cp "$g/GUIDE.md" "$g/AGENTS.md"
want "noticed: a guide in AGENTS.md" 'long "$g" | grep -qx "$g/AGENTS.md"'
for l in '@GUIDE.md' 'Before you work, read @GUIDE.md and (@docs/guide.md).' '- @GUIDE.md'; do
  echo "$l" >"$g/AGENTS.md"
  want "noticed in AGENTS.md: $l" '[ -n "$(imports "$g")" ]'
done
printf 'Write to @someone, or me@GUIDE.md. `@GUIDE.md`\n```sh\necho @GUIDE.md\n```\n' >"$g/AGENTS.md"
want "a name, an address and code load nothing" '[ -z "$(imports "$g")" ]'

# The command from CONTRIBUTING.md that reads one section
grep "^awk -v h=" "$here/.github/CONTRIBUTING.md" | sed "s/## Tickets/## Section 7/; s|docs/setup\.md|GUIDE.md|" >"$tmp/section"
want "CONTRIBUTING.md says how to read one section" '[ -s "$tmp/section" ]'
want "it prints that section and no other" '[ "$(cd "$g" && sh "$tmp/section" | grep -c "^## ")" = 1 ] && (cd "$g" && sh "$tmp/section") | grep -q "Advice number 7\." && ! (cd "$g" && sh "$tmp/section") | grep -Eq "number (6|8|70)\."'
echo "Reading section 7 gives $(cd "$g" && sh "$tmp/section" | wc -c | tr -d ' ') of $(wc -c <"$g/GUIDE.md" | tr -d ' ') bytes"
sed 's/## Section 7/## Section 777/' "$tmp/section" >"$tmp/none"
want "a heading that does not exist is an error" '! (cd "$g" && sh "$tmp/none")'
exit $bad
