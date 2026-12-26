#!/bin/sh
# Shows what stands in each request that scripts/upkeep.sh sends for a small ticket, and that
# nothing else gets in.
#
#   sh context.test.sh
#
# GitHub is the stand-in from upkeep.test.sh, and the agent only writes down what it gets. What a
# real agent loads by itself, such as AGENTS.md, comes on top and is not counted.
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
unset DRY LIMIT CHECK_LIMIT TESTS
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "WRONG $1"; bad=1; fi; }
mkdir "$tmp/bin" "$tmp/part"
sed -n "/^cat >.*bin\/gh\" <<'G'\$/,/^G\$/p" "$here/upkeep.test.sh" | sed '1d;$d' >"$tmp/bin/gh"
[ -s "$tmp/bin/gh" ] || { echo "WRONG no stand-in for gh in upkeep.test.sh"; exit 1; }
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
6 review review.md, ticket, comment, finding-1, finding-2
E
names plain >"$tmp/names"; diff "$tmp/expected" "$tmp/names"
want "each request has its instructions, the ticket and the findings that it needs, once" 'cmp -s "$tmp/expected" "$tmp/names"'
want "nothing stands in a request twice" '[ "$(twice plain)" = 0,0,0,0,0,0 ]'

# The same project with a lot to read in it
notes() { mkdir -p "$1/notes"; perl -e 'print "What we once talked about, see the notes.\n" x 5000' >"$1/notes/old.md"
  perl -e 'print "# Guide\n"; for (1..200) { print "\n## Section $_\n\n", "Advice number $_. " x 40, "\n" }' >"$1/GUIDE.md"; }
project notes; notes "$tmp/notes/p"; start notes
echo "Bytes without notes and a guide: $(bytes plain). With $(cat "$tmp/notes/p/GUIDE.md" "$tmp/notes/p/notes/old.md" | wc -c | tr -d ' ') bytes of them: $(bytes notes)"
want "notes and a large guide in the project do not change a request" '[ "$(bytes plain)" = "$(bytes notes)" ]'

# Both looks have to notice something
project guide; notes "$tmp/guide/p"; head -c 50000 "$tmp/guide/p/GUIDE.md" >>"$tmp/guide/p/.agents/ticket.md"; start guide
want "a guide pasted into the instructions is noticed" '[ -s "$tmp/guide/hub/input.6" ] && [ "$(bytes plain)" != "$(bytes guide)" ]'
project double; cat "$here/.agents/review.md" >>"$tmp/double/p/.agents/review.md"; start double
want "instructions that stand there twice are noticed" '[ "$(twice double)" != 0,0,0,0,0,0 ] && names double | grep -q "review.md x2"'

# A line such as @GUIDE.md makes some agents load the whole file in every session
imports() { grep -nE '^[[:space:]]*@' "$1/AGENTS.md" "$1/CLAUDE.md" 2>/dev/null | grep -v 'CLAUDE.md:[0-9]*:@AGENTS.md$'; }
imports "$here"
want "AGENTS.md and CLAUDE.md load no other file" '! imports "$here" >/dev/null'
echo '@GUIDE.md' >"$tmp/guide/p/AGENTS.md"
want "one that does is noticed" 'imports "$tmp/guide/p" >/dev/null'

# The command from CONTRIBUTING.md that reads one section
grep "^awk -v h=" "$here/CONTRIBUTING.md" | sed "s/## Tickets/## Section 7/; s/SETUP\.md/GUIDE.md/" >"$tmp/section"
want "CONTRIBUTING.md says how to read one section" '[ -s "$tmp/section" ]'
want "it prints that section and no other" '[ "$(cd "$tmp/guide/p" && sh "$tmp/section" | grep -c "^## ")" = 1 ] && (cd "$tmp/guide/p" && sh "$tmp/section") | grep -q "Advice number 7\." && ! (cd "$tmp/guide/p" && sh "$tmp/section") | grep -Eq "number (6|8|70)\."'
echo "Reading section 7 gives $(cd "$tmp/guide/p" && sh "$tmp/section" | wc -c | tr -d ' ') of $(wc -c <"$tmp/guide/p/GUIDE.md" | tr -d ' ') bytes"
sed 's/## Section 7/## Section 777/' "$tmp/section" >"$tmp/none"
want "a heading that does not exist is an error" '! (cd "$tmp/guide/p" && sh "$tmp/none")'
exit $bad
