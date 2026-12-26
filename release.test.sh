#!/bin/sh
# Tests release-check.sh with a repository and evidence that are made up.
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
bad=0
want() { if eval "$2"; then echo "ok    $1"; else echo "WRONG $1"; cat "$tmp/out"; bad=1; fi; }
git init -q -b main "$tmp/r"; cd "$tmp/r" || exit 2
(cd "$here" && cp -Rp release-check.sh snapshot.sh scripts .githooks .agents .github .claude .codex .gemini opencode.json "$tmp/r/")
echo 9.8.7 >VERSION
printf '# Changelog\n\n## Unreleased\n\n## 9.8.7, 2026-12-31\n\n- Made up\n\n## 9.8.6, 2026-12-01\n\n- Older\n' >CHANGELOG.md
printf '# Release readiness v1\n\nReadiness also requires every\ngate to pass. The gates are isolation (I1–I5), protected merge (G1 and G3),\nrollback (G2) and real-world evaluation (R1–R5).\n' >SCORECARD.md
git add -A; git commit -qm release
all='G1 G2 G3 I1 I2 I3 I4 I5 R1 R2 R3 R4 R5'
rows() { # evidence for this commit, made up
  printf 'check\trevision\tenvironment\tcommand\texpected\tobserved\tstatus\n'
  for g in $all; do printf '%s\t%s\tmade up\tsh example\tworks\tmade up output\tPass\n' "$g" "$(git rev-parse HEAD)"; done
}
check() { sh release-check.sh "${v:-9.8.7}" "${c:-HEAD}" "$tmp/e.tsv" >"$tmp/out" 2>&1; code=$?; }
only() { [ $code = 1 ] && [ "$(grep -c '^WRONG' "$tmp/out")" = 1 ] && grep -qF -- "$1" "$tmp/out"; }

rows >"$tmp/e.tsv"; check
want "everything fits: passes, and says that a person decides" '[ $code = 0 ] && grep -q "for you to decide" "$tmp/out"'
want "it names the 13 gates and the score" 'grep -qx "Gates: $all" "$tmp/out" && grep -q "Score: 26/100" "$tmp/out"'
want "it leaves nothing behind" '[ -z "$(git status --porcelain)" ] && [ -z "$(git tag)" ] && [ "$(git rev-list --count --all)" = 1 ]'

v=9.8.8; check; v=''
want "another version: each place that does not fit is named" '[ $code = 1 ] && [ "$(grep -c ^WRONG "$tmp/out")" = 3 ] && grep -q "VERSION: is 9.8.7" "$tmp/out" && grep -q "CHANGELOG.md: the newest entry" "$tmp/out" && grep -q "snapshot.sh: writes" "$tmp/out"'
v=9.8; check; v=''
want "a version that is none" '[ $code = 1 ] && grep -q "not like 1.2.3" "$tmp/out"'

# row <gate> <perl>: changes the evidence for one gate
row() { rows | G=$1 perl -pe "if (/^\$ENV{G}\t/) { $2 }" >"$tmp/e.tsv"; check; }
row G2 '$_ = ""'
want "no result for the rollback" 'only "e.tsv: no result for gate G2"'
row G2 's/\t[0-9a-f]{40}\t/"\t" . "0" x 40 . "\t"/e'
want "evidence from another commit" 'only "G2 revision is 0000"'
row G2 's/\t([0-9a-f]{7})[0-9a-f]{33}\t/\t$1\t/'
want "a short commit number is not exact" 'only "G2 revision is"'
for s in Fail Unknown Stale pass ''; do
  row I3 "s/Pass\$/$s/"
  want "status: ${s:-empty}" 'only "I3 status is"'
done
for f in 2:environment 3:command 4:expected 5:observed; do
  row R5 '@f = split /\t/, $_, -1; $f['"${f%:*}"'] = "-"; $_ = join "\t", @f'
  want "no ${f#*:}" 'only "R5 ${f#*:} is \"-\""'
done
for t in '' unknown N/A TODO. '—' '...' 'not run'; do
  row G3 "s,made up output,$t,"
  want "observed \"$t\" is no evidence" 'only "G3 observed is \"$t\""'
done
row G1 '$_ .= $_'
want "two rows for one gate" 'only "G1 stands there 2 times"'
row G1 'my $f = $_; $f =~ s/Pass/Fail/; $_ .= $f'
want "a pass does not hide a fail" '[ $code = 1 ] && grep -q "G1 status is Fail" "$tmp/out"'
for f in 'G2 ' g2 G22; do
  row G2 'my $f = $_; $f =~ s/^G2/'"$f"'/; $f =~ s/Pass/Fail/; $_ .= $f'
  want "a failed row for \"$f\" is not left out" 'only "\"$f\" is no check of the scorecard"'
done
row G2 's/Pass/Pass\tFail/'
want "nor is a field too many" '[ $code = 1 ] && grep -q "has 8 fields, not 7" "$tmp/out"'
rows | sed '1s/observed.status/status	observed/' >"$tmp/e.tsv"; check
want "another order of the fields" 'only "\"check\" is no check"'
{ rows; printf 'V1\t%s\tx\tx\tx\tx\tFail\n' "$(git rev-parse HEAD)"; } >"$tmp/e.tsv"; check
want "a failed check that is no gate only costs points, and is named" '[ $code = 0 ] && grep -q "No gate, no points: V1 is Fail" "$tmp/out" && grep -q "Score: 26/100" "$tmp/out"'
{ rows; for a in A C U V K S D; do for n in 1 2 3 4 5; do echo "$a$n"; done; done | sed 1,2d | while read -r id; do printf '%s\t%s\tx\tx\tx\tx\tPass\n' "$id" "$(git rev-parse HEAD)"; done; } >"$tmp/e.tsv"; check
want "the score counts two points for each pass" '[ $code = 0 ] && grep -q "Score: 92/100" "$tmp/out"'
{ rows; printf 'C1\t%s\tx\tx\tx\tx\tPass\nK1\t%s\tx\tx\tx\tx\tFial\n' 0000 "$(git rev-parse HEAD)"; } >"$tmp/e.tsv"; check
want "a row that is wrong is named, also if it is no gate" '[ "$code $(grep -c ^WRONG "$tmp/out")" = "1 2" ] && grep -q "C1 revision is 0000" "$tmp/out" && grep -q "K1 status is Fial" "$tmp/out"'
: >"$tmp/e.tsv"; check
want "no evidence at all: each gate is named" '[ $code = 1 ] && [ "$(grep -c "no result for gate" "$tmp/out")" = 13 ]'

# commit <perl> <file>: another commit with evidence that fits it
commit() { perl -0777 -pi -e "$1" "$2"; git commit -qam x; rows >"$tmp/e.tsv"; check; git reset -q --hard HEAD~1; }
commit 's/## Unreleased\n/## Unreleased\n\n- Forgotten\n/' CHANGELOG.md
want "something is left under Unreleased" 'only "\"Unreleased\" still has entries"'
commit 's/, 2026-12-31//' CHANGELOG.md
want "no date" 'only "has no date"'
commit 's/2026-12-31/2026-99-99/' CHANGELOG.md
want "a date that is none" 'only "has no date"'
commit 's/- Made up\n/### New\n/' CHANGELOG.md
want "only a heading" 'only "has no text"'
commit 's/## Unreleased\n/### Unreleased\n\n- Forgotten\n/' CHANGELOG.md
want "Unreleased with another heading" 'only "\"Unreleased\" still has entries"'
commit 's/- Made up\n//' CHANGELOG.md
want "no text" 'only "has no text"'
commit 's/## 9\.8\.7/## 9.9.0, 2026-12-31\n\n- Newer\n\n## 9.8.7/' CHANGELOG.md
want "the version is not the newest entry" 'only "the newest entry is \"9.9.0, 2026-12-31\""'
commit 's/\$\(cat VERSION\)/1.0.0/' snapshot.sh
want "an installation would write another version" 'only "snapshot.sh: writes \"Leftlane 1.0.0\""'
commit 's/The gates are/Perhaps/' SCORECARD.md
want "the scorecard names no gates" 'only "SCORECARD.md: the gates in it are \"missing\""'
for f in 'I1–I5/I1 to I5' 'I1–I5/I1—I5' 'I5\)/I5, all.)' ', protected merge \(G1 and G3\)/'; do
  commit "s/$f/" SCORECARD.md
  want "gates that are written differently or left out: $f" 'only "SCORECARD.md: the gates in it are"'
done
commit 's/readiness v1/readiness v2/; s/\z/\nCost (K1) is a gate too.\n/' SCORECARD.md
want "another version of the scorecard, with a gate in another place" 'only "SCORECARD.md: is not \"Release readiness v1\""'
echo 9.9.9 >VERSION; git commit -qam later; rows >"$tmp/e.tsv"; c=HEAD~1; check; c=''
want "evidence for a later commit does not count, and its files are not read" '[ $code = 1 ] && [ "$(grep -c ^WRONG "$tmp/out")" = 13 ] && [ "$(grep -c "revision is" "$tmp/out")" = 13 ]'
git reset -q --hard HEAD~1; rows >"$tmp/e.tsv"; echo 1.1.1 >VERSION; check; git checkout -q VERSION
want "files in the folder that are not committed do not count" '[ $code = 0 ]'
c=nothing; check; c=''
want "a commit that does not exist" '[ $code = 2 ]'

# The real scorecard, once it is here
if [ -f "$here/SCORECARD.md" ]; then
  cp "$here/SCORECARD.md" .; git add -A; git commit -qm scorecard; rows >"$tmp/e.tsv"; check
  want "SCORECARD.md of this repository has the same 13 gates" 'grep -qx "Gates: $all" "$tmp/out"'
else echo "SCORECARD.md is not here yet, so only the made up one was read"; fi
exit $bad
