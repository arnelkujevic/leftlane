#!/bin/sh
usage() {
  cat <<'E'
Says if a version, a commit and the evidence for it belong together. Changes nothing and needs no network.

  sh release-check.sh <version> <commit> <evidence.tsv>

It looks at the files of that commit, not at the ones in your folder. RELEASE.md describes the evidence.
E
  exit 2
}
[ $# = 3 ] || usage
version=$1 evidence=$3
[ -f "$evidence" ] || { echo "$evidence: no such file"; exit 2; }
evidence=$(cd "$(dirname "$evidence")" && pwd)/$(basename "$evidence")
cd "$(dirname "$0")" || exit 2
commit=$(git rev-parse -q --verify "$2^{commit}") || { echo "commit: $2 is not in this repository"; exit 2; }
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/kit" "$tmp/project"
git archive "$commit" | tar -xf - -C "$tmp/kit" || exit 2
: >"$tmp/wrong"
no() { echo "$*" >>"$tmp/wrong"; }

echo "$version" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+' || no "version: $version is not like 1.2.3"
is=$(cat "$tmp/kit/VERSION" 2>/dev/null)
[ "$is" = "$version" ] || no "VERSION: is ${is:-missing}, not $version"

# The newest entry has to be this version, with a date and a text, and nothing may wait above it
V=$version perl -ne '
  if (/^## (?!\[?Unreleased)(.*?)\s*$/i) { $at = $1; push @heads, $at; next }
  $at = "Unreleased" if /^#+\s*\[?Unreleased/i;
  $text{$at} .= $_ if defined $at && /\S/ && !/^#/; # a heading alone is no text
  END {
    print "CHANGELOG.md: \"Unreleased\" still has entries\n" if $text{Unreleased};
    my ($new) = grep { $_ ne "Unreleased" } @heads;
    $new = "nothing" unless defined $new;
    if ($new !~ /^\Q$ENV{V}\E(,|$)/) { print "CHANGELOG.md: the newest entry is \"$new\", not $ENV{V}\n" }
    else {
      print "CHANGELOG.md: \"$new\" has no date such as $ENV{V}, 2026-12-31\n" if $new !~ /^\Q$ENV{V}\E, \d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$/;
      print "CHANGELOG.md: \"$new\" has no text\n" unless $text{$new};
    }
  }' "$tmp/kit/CHANGELOG.md" >>"$tmp/wrong" 2>/dev/null || no "CHANGELOG.md: missing"

# What an installation of this commit writes down about itself
cp -R "$tmp/kit/." "$tmp/project/" && rm -f "$tmp/project/.agents/installed"
sh "$tmp/kit/snapshot.sh" "$tmp/project" >/dev/null 2>&1
is=$(sed -n 1p "$tmp/project/.agents/installed" 2>/dev/null)
[ "$is" = "Leftlane $version" ] || no "snapshot.sh: writes \"$is\" to .agents/installed, not \"Leftlane $version\""

# The gates of scorecard v1. The one in the commit has to name the same: "The gates are isolation (I1–I5), ..."
gates='G1 G2 G3 I1 I2 I3 I4 I5 R1 R2 R3 R4 R5'
perl -0777 -ne '
  s/\xe2\x80\x93/-/g;
  my ($text) = /The gates are (.*?)\./s or exit;
  while ($text =~ /([A-Z])(\d+)(?:\s*-\s*\1?(\d+))?/g) { print "$1$_\n" for $2 .. ($3 || $2) }
' "$tmp/kit/SCORECARD.md" 2>/dev/null | sort -u >"$tmp/gates"
is=$(paste -sd ' ' "$tmp/gates")
[ "$is" = "$gates" ] || no "SCORECARD.md: the gates in it are \"${is:-missing}\", this script knows \"$gates\""
# Another version may have other gates, said in another place
grep -qx '# Release readiness v1' "$tmp/kit/SCORECARD.md" 2>/dev/null || no "SCORECARD.md: is not \"Release readiness v1\", which this script knows"
GATES=$gates F=$(basename "$evidence") C=$commit perl -e '
  my @gates = split / /, $ENV{GATES};
  open my $e, "<", shift or die;
  my @names = qw(check revision environment command expected observed status);
  my (%rows, %pass);
  while (<$e>) {
    s/\r?\n\z//; next if !/\S/ || $_ eq join "\t", @names;
    my @f = split /\t/, $_, -1;
    # A row that is left out could be the one that failed
    if (@f != @names) { print "$ENV{F}:$.: has " . @f . " fields, not " . @names . "\n"; next }
    if ($f[0] !~ /^[ACUVIGKSDR][1-5]$/) { print "$ENV{F}:$.: \"$f[0]\" is no check of the scorecard\n"; next }
    my %r; @r{@names} = @f; $r{line} = $.;
    push @{$rows{$r{check}}}, \%r;
  }
  for my $id (sort keys %rows) {
    my @r = @{$rows{$id}};
    print "$ENV{F}: $id stands there " . @r . " times\n" if @r > 1;
    for my $r (@r) {
      my $gate = grep { $_ eq $id } @gates;
      my @bad;
      push @bad, "revision is " . ($r->{revision} || "empty") . ", not $ENV{C}" if $r->{revision} ne $ENV{C} && ($gate || $r->{status} eq "Pass");
      for (@names[2 .. 5]) {
        push @bad, "$_ is \"$r->{$_}\"" if $r->{$_} =~ m{^\W*(unknown|n/?a|none|todo|tbd|pending|missing|skipped|no evidence|not (run|tried|tested))?\W*$}i;
      }
      if ($r->{status} !~ /^(Pass|Fail|Unknown|Stale)$/) { push @bad, "status is " . ($r->{status} || "empty") . ", not Pass, Fail, Unknown or Stale" }
      elsif ($r->{status} ne "Pass") {
        if ($gate) { push @bad, "status is $r->{status}, not Pass" }
        else { print STDERR "No gate, no points: $id is $r->{status}\n"; next }
      }
      $pass{$id} = 1 if !@bad && @r == 1;
      print "$ENV{F}:$r->{line}: $id $_\n" for @bad;
    }
  }
  for (@gates) { print "$ENV{F}: no result for gate $_\n" unless $rows{$_} }
  my $n = keys %pass;
  print STDERR "Gates: " . join(" ", @gates) . "\nScore: " . 2 * $n . "/100 with passes for this commit. The target of 96 is not checked here\n";
' "$evidence" >>"$tmp/wrong" 2>"$tmp/score" || no "$(basename "$evidence"): cannot be read"

echo "Version $version, commit $commit"
cat "$tmp/score"
if [ -s "$tmp/wrong" ]; then sed 's/^/WRONG /' "$tmp/wrong"; exit 1; fi
echo "ok    version, changelog, snapshot and the evidence for each gate belong to this commit"
echo "Nothing was published. If the evidence is true, and if you release this, is for you to decide."
