#!/bin/sh
# Shows what stands in each request that scripts/upkeep.sh sends for a small ticket, and goes red
# if more gets in.
#
#   sh context.test.sh
#
# GitHub is the stand-in from upkeep.test.sh, and the agent only writes down what it gets. What a
# real agent loads by itself, such as AGENTS.md, comes on top and is not counted.
here=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
unset DRY LIMIT CHECK_LIMIT TESTS
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "WRONG $1"; bad=1; fi; }
mkdir "$tmp/bin" "$tmp/part"
cp -p "$here/tests/mock-gh" "$tmp/bin/gh"
# The first review finds one thing, the second another one, the third nothing
cat >"$tmp/bin/agent" <<'A'
#!/bin/sh
n=$(($(ls "$HUB" | grep -c '^input\.') + 1))
printf '%s' "$1" >"$HUB/input.$n"
case $n in
1) echo x >fee ;;
2) echo "Important: the first thing is wrong" ;;
4) echo "Important: the second thing is wrong" ;;
6) echo "Nothing found" ;;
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

# Opt-in skill recipes: zero default prompt growth, verified commit citations, unknown markers
check_citations() {
  shas=$(grep -RhoE 'commit: [0-9a-f]{7,40}' "$1" 2>/dev/null | awk '{print $2}' | sort -u)
  [ -n "$shas" ] || return 1
  for sha in $shas; do
    git -C "$here" cat-file -e "$sha^{commit}" 2>/dev/null || { echo "bad commit: $sha"; return 1; }
  done
}
want "opt-in skills exist" '[ -s "$here/skills/design-principles/SKILL.md" ] && [ -s "$here/skills/project-goals/SKILL.md" ] && [ -s "$here/skills/empirical-research/SKILL.md" ]'
want "opt-in skills cite only real repository commits" 'check_citations "$here/skills"'
cp -R "$here/skills" "$tmp/bad-skills"
echo 'commit: deadbeefdeadbeef' >>"$tmp/bad-skills/empirical-research/SKILL.md"
want "planted invented commit citation is rejected" '! check_citations "$tmp/bad-skills" >/dev/null 2>&1'
want "opt-in skills cover all three worked domains and unknown marker" 'grep -rqi "snapshot corruption" "$here/skills" && grep -rqi "stale policy" "$here/skills" && grep -rqi "unsupported speed claim" "$here/skills" && grep -rq "unknown" "$here/skills"'
exit $bad
