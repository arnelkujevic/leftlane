#!/bin/sh
# Kit only. Installed hooks and jobs must still work when copied on their own.
cd "$(dirname "$0")/.." || exit 2
case $1 in --check|--write) ;; *) echo "usage: sh scripts/render-policy.sh --check|--write" >&2; exit 2 ;; esac
exec perl - "$1" <<'PERL'
use strict;
use warnings;
use JSON::PP qw(decode_json encode_json);
undef $/;
my $mode = shift;
sub read_file {
    my ($file) = @_;
    -f $file && !-l $file or die "$file: expected an ordinary file\n";
    open my $fh, '<', $file or die "$file: $!\n";
    return scalar <$fh>;
}
my $p = decode_json(read_file('scripts/policy.json'));
my $s = $p->{seconds};
for (qw(suite stop hook check agent checks ci)) {
    ($s->{$_} // '') =~ /^[1-9]\d*$/ or die "policy.json: use whole seconds for $_\n";
}
$s->{suite} < $s->{stop} && $s->{stop} < $s->{hook} && $s->{ci} % 60 == 0
    or die "policy.json: keep suite < stop < hook and use whole minutes for CI\n";
my @paths = (@{$p->{files}}, @{$p->{directories}});
for (@paths) {
    m{\A[\w./-]+\z} && !m{(?:\A/|(?:\A|/)\.\.?(?:/|\z)|/\z)} or die "policy.json: bad gate path $_\n";
}
sub choices { join '|', map { s/\./\\./gr } @{$_[0]} }
my $gate = '^((' . choices($p->{files}) . ')$|(' . choices($p->{directories}) . ')/)';
my @deny;
for my $rule (@{$p->{deny}}) {
    if (!ref $rule) { push @deny, $rule; next }
    for my $git ('git', 'git -C *') { push @deny, map { "$git $_" } @{$rule->{git}} }
}
for ($p->{tests}, $p->{key}) {
    defined && length && !/['\r\n]/ or die "policy.json: expected a single shell-quoted pattern\n";
}
my %files;
sub replace {
    my ($file, $where, $value, $expected) = @_;
    $files{$file} //= read_file($file);
    my $count = $files{$file} =~ s/$where/$value/g;
    $count == ($expected // 1) or die "$file: update the matching rule in scripts/render-policy.sh\n";
}
for (qw(scripts/stop.sh scripts/upkeep.sh)) {
    replace($_, qr/(?<=grep -E ')\^\([^'\n]+(?=')/, $gate);
}
for (qw(scripts/upkeep.sh scripts/land.sh)) {
    replace($_, qr/(?<=^tests=\$\{TESTS:-')[^'\n]+(?=')/m, $p->{tests});
}
replace('scripts/land.sh', qr/(?<=^  locks=\$\(git diff --name-only "\$onto\.\.\.\$head" -- ).+(?= \| paste)/m, join(' ', @paths));
for (qw(scripts/check.sh .githooks/pre-push)) {
    replace($_, qr{(?<=if \(/)[^/\n]+(?=/\) \{)}, $p->{key});
}
replace('scripts/check.sh', qr{(?<=perl scripts/limit )\d+(?= sh "tests/)}, $s->{suite});
replace('scripts/stop.sh', qr/(?<=CHECK_LIMIT:-)\d+/, $s->{stop});
replace('scripts/upkeep.sh', qr/(?<=CHECK_LIMIT:-)\d+/, $s->{check}, 2);
replace('scripts/upkeep.sh', qr/(?<=\bLIMIT:-)\d+/, $s->{agent}, 3);
replace('scripts/land.sh', qr/(?<=\bLIMIT:-)\d+/, $s->{check}, 2);
replace('scripts/land.sh', qr/(?<=CHECKS:-)\d+/, $s->{checks}, 2);
replace('.github/workflows/check.yml', qr/(?<=timeout-minutes: )\d+/, $s->{ci} / 60);

# Edit only kit-owned settings. The updater handles project-specific overlays.
sub settings {
    my ($file, $filter) = @_;
    open my $jq, '-|', 'jq', '-e', '--argjson', 'rules', encode_json(\@deny),
        '--argjson', 'hook', $s->{hook}, '
        def deadline($event; $scale):
          def stops: .hooks[$event][].hooks[] | select(.command | contains("scripts/stop.sh"));
          if ([stops] | length) != 1 then error("expected one stop command")
          else (stops | .timeout) = ($hook * $scale) end;
        ' . $filter, $file or die "jq: $!\n";
    $files{$file} = <$jq>;
    close $jq or die "$file: check the command and JSON structure\n";
}
settings('.claude/settings.json', 'deadline("Stop"; 1) |
    .permissions.deny |= (. + (($rules | map("Bash(" + . + ")")) - .))');
settings('opencode.json', '.permission.bash += ($rules | map({key: ., value: "deny"}) | from_entries)');
settings('.codex/hooks.json', 'deadline("Stop"; 1)');
settings('.gemini/settings.json', 'deadline("AfterAgent"; 1000)');

my $bad = 0;
for my $file (sort keys %files) {
    next if read_file($file) eq $files{$file};
    if ($mode eq '--check') {
        print "$file differs from scripts/policy.json. Fix: sh scripts/render-policy.sh --write\n";
        $bad = 1;
    } else {
        open my $out, '>', $file or die "$file: $!\n";
        print $out $files{$file} or die "$file: $!\n";
        close $out or die "$file: $!\n";
    }
}
exit $bad;
PERL
