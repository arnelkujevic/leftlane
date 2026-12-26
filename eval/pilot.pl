#!/usr/bin/env perl
# Does the same tickets with two versions of the instructions in .agents/ticket.md, and grades what came out.
# PROTOCOL.md says what it can show and what not.
#
#   perl eval/pilot.pl plan                     the runs in their order, the highest cost, and what an approval looks like
#   perl eval/pilot.pl dry <new folder>         all of it with a stand-in for the agent: offline, free, no approval
#   perl eval/pilot.pl run <approval> <new folder>    COSTS MONEY: starts claude for each run
#   perl eval/pilot.pl report <folder>          the report again
use strict;
use warnings;
use Cwd 'abs_path';
use Digest::SHA 'sha256_hex';
use File::Basename 'dirname';
use File::Copy qw(copy move);
use File::Path qw(make_path remove_tree);
use File::Temp 'tempdir';
use JSON::PP;
use POSIX ();
use Time::HiRes 'time';

my $eval = abs_path(dirname($0));
my $root = dirname($eval);
my $json = JSON::PP->new->utf8->canonical->allow_nonref;

sub slurp { my $f = shift; open my $in, '<:raw', $f or die "$f: $!\n"; local $/; return scalar(<$in>) // '' }
sub spew { my ($f, $text) = @_; open my $o, '>:raw', $f or die "$f: $!\n"; print $o $text; close $o or die "$f: $!\n" }

# Every file below a path, without it in front. '' for the path itself if it is a file
sub files {
    my ($top, $below) = (@_, '');
    my $path = $below eq '' ? $top : "$top/$below";
    return $below unless -d $path;
    opendir my $d, $path or die "$path: $!\n";
    return map { files($top, $below eq '' ? $_ : "$below/$_") } sort grep { !/^\.\.?$/ } readdir $d;
}
sub hash { my $top = shift; return sha256_hex(join '', map { "$_\0" . sha256_hex(slurp($_ eq '' ? $top : "$top/$_")) . "\n" } files($top)) }

my $plan = $json->decode(slurp("$eval/plan.json"));
# Everything that decides what a run does. The other files are pinned in the plan
my $id = substr sha256_hex(slurp("$eval/plan.json") . slurp("$eval/pilot.pl")), 0, 16;

sub changed { return grep { (eval { hash("$root/$_") } // '') ne $plan->{pins}{$_} } sort keys %{ $plan->{pins} } }
sub pinned {
    my @changed = changed();
    die join '', map { "$_ is not the one that the plan names. It has " . hash("$root/$_") . "\n" } @changed if @changed;
}

# The same order on every machine: sorted by a hash that holds the seed. Both versions of a pair run one after the
# other, and for each model they take turns in being the first
sub order {
    my @pairs;
    for my $task (@{ $plan->{tasks} }) {
        for my $model (@{ $plan->{models} }) { push @pairs, map { { task => $task->{name}, model => $model, repeat => $_ } } 1 .. $plan->{repeats} }
    }
    my $key = sub { sha256_hex(join '|', $plan->{seed}, @_) };
    my $name = sub { join '|', @{ $_[0] }{qw(task model repeat)} };
    my (@runs, %turn);
    for my $p (sort { $key->($name->($a)) cmp $key->($name->($b)) } @pairs) {
        my @both = sort { $key->($p->{model}, $a) cmp $key->($p->{model}, $b) } keys %{ $plan->{versions} };
        for my $v ($turn{ $p->{model} }++ % 2 ? reverse @both : @both) {
            push @runs, { %$p, version => $v, n => @runs + 1 };
        }
    }
    $_->{id} = sprintf '%02d-%s-%s-%d-%s', @$_{qw(n task model repeat version)} for @runs;
    return @runs;
}

sub highest { my $all = $plan->{run_usd} * (() = order()); return $all < $plan->{total_usd} ? $all : $plan->{total_usd} }

# What a person has to have written before anything is started that costs money or sends data
sub approved {
    my ($file, $folder) = @_;
    my %said;
    for (split /\n/, slurp($file)) { $said{$1} = $2 if /^\s*(\w+)\s*=\s*(.*?)\s*$/ }
    my @no;
    push @no, "plan=$id is missing: an approval is only for the plan as it is now" unless ($said{plan} // '') eq $id;
    push @no, 'budget_usd= has to be an amount above 0' unless ($said{budget_usd} // '') =~ /^\d+(\.\d+)?$/ && $said{budget_usd} > 0;
    push @no, 'data=yes is missing: the projects, tickets and instructions are sent to the provider' unless ($said{data} // '') eq 'yes';
    push @no, "folder=$folder is missing: an approval is for one pilot, and names the folder of its results from / on" unless $folder =~ m{^/} && ($said{folder} // '') eq $folder;
    push @no, 'approved_by= has to name a person' unless ($said{approved_by} // '') =~ /\w/;
    die "Not approved, nothing was started.\n", map { "- $_\n" } @no if @no;
    return $said{budget_usd} < $plan->{total_usd} ? $said{budget_usd} : $plan->{total_usd};
}

# Runs a command with files for input and output. Returns its exit code, 128 and more for a signal
my $child;
$SIG{INT} = $SIG{TERM} = $SIG{HUP} = sub { if ($child) { kill TERM => $child; waitpid $child, 0 } exit 130 }; # scripts/limit ends the agent
sub start {
    my ($dir, $in, $out, $err, @command) = @_;
    my $pid = fork // die "cannot start a process: $!\n";
    if (!$pid) {
        $SIG{$_} = 'DEFAULT' for qw(INT TERM HUP);
        chdir $dir or POSIX::_exit(127);
        open STDIN, '<', $in; open STDOUT, '>', $out; open STDERR, '>', $err;
        { no warnings 'exec'; exec { $command[0] } @command; }
        print STDERR "$command[0]: $!\n"; POSIX::_exit(127);
    }
    $child = $pid;
    waitpid $pid, 0;
    $child = 0;
    return $? & 127 ? 128 + ($? & 127) : $? >> 8;
}

sub quiet { my $dir = shift; return start($dir, ('/dev/null') x 3, @_) }

sub fresh { # a new copy of the project with one commit, the same one each time
    my ($project, $work) = @_;
    for my $f (files("$eval/projects/$project")) { make_path(dirname("$work/$f")); copy("$eval/projects/$project/$f", "$work/$f") or die "$f: $!\n" }
    local @ENV{qw(GIT_AUTHOR_DATE GIT_COMMITTER_DATE)} = ('2026-01-01T00:00:00Z') x 2;
    quiet($work, 'git', @$_) and die "git @$_ failed\n" for [qw(init -q)], [qw(config user.name pilot)], [qw(config user.email pilot@example.com)], [qw(add -A)], [qw(commit -qm Start)];
    chomp(my $commit = `git -C '$work' rev-parse HEAD`);
    return $commit;
}

sub agent { # both versions get the same command for a model
    my $model = shift;
    return ('claude', '-p', '--safe-mode', '--strict-mcp-config', '--no-session-persistence', '--output-format', 'json',
        '--permission-mode', 'dontAsk', '--permission-prompts', 'none', "--tools=$plan->{tools}", "--allowedTools=$plan->{tools}",
        '--model', $model, '--effort', $plan->{effort}, '--max-budget-usd', $plan->{run_usd});
}

sub number { my $v = shift; return defined $v && !ref $v && $v =~ /^\d+(\.\d+)?([eE][-+]?\d+)?$/ ? $v + 0 : undef }

sub one { # a run: a fresh copy, a fresh session, then the grader
    my ($run, $out, $seconds, @command) = @_;
    my ($task) = grep { $_->{name} eq $run->{task} } @{ $plan->{tasks} };
    my $keep = "$out/runs/$run->{id}";
    make_path($keep);
    my $work = tempdir(CLEANUP => 1) . '/project';
    mkdir $work or die "$work: $!\n";
    my $commit = fresh($task->{project}, $work);
    # The same text as from upkeep.sh: the instructions, the ticket, the time
    (my $instructions = slurp("$root/$plan->{versions}{ $run->{version} }")) =~ s/\n+\z//;
    spew("$keep/prompt", "$instructions\n\n" . slurp("$eval/tasks/$task->{name}/ticket.md") . "\nYou have " . int($plan->{seconds} / 60) . " minutes, then you are stopped.\n");

    my $began = time;
    # When the agent is done, end what it left running, so that it cannot change files or slow down other runs.
    # That ends the whole group with this small program, so it writes the exit code into a file first
    my $then = 'my $f = shift; system { $ARGV[0] } @ARGV; my $c = $? == -1 ? 127 : $? & 127 ? 128 + ($? & 127) : $? >> 8; open my $o, ">", $f; print $o $c; close $o; kill KILL => -getpgrp';
    my $code = start($work, "$keep/prompt", "$keep/output.json", "$keep/errors", $^X, "$root/scripts/limit", $seconds, $^X, '-e', $then, "$keep/code", @command);
    $code = slurp("$keep/code") if $code == 137 && -s "$keep/code";
    my $took = sprintf '%.1f', time - $began;
    my $said = eval { $json->decode(slurp("$keep/output.json")) };
    $said = {} unless ref $said eq 'HASH';
    my $answer = $said->{result};
    $answer = '' if !defined $answer || ref $answer;
    { my $bytes = $answer; utf8::encode($bytes); spew("$keep/answer", $bytes); }
    my $outcome = $code == 130 || $code == 143 ? 'interrupted'
        : $code == 124 ? 'time limit'
        : ($said->{subtype} // '') eq 'error_max_budget_usd' ? 'run budget'
        : $code || $said->{is_error} ? 'agent error'
        : $answer !~ /\S/ ? 'no answer'
        : $answer =~ /^Question:/m ? 'asked' : 'says done';

    # Without this, the graders would not see new files
    my $seen = quiet($work, qw(git add -A)) || start($work, '/dev/null', "$keep/result.patch", '/dev/null', qw(git diff --cached --binary), $commit);
    my @changed = changed();
    $outcome = 'files changed' if @changed;
    my $graded = $seen || @changed ? 0 : start($work, '/dev/null', "$keep/grade", "$keep/grade.errors", $^X, "$root/scripts/limit", 60, 'sh', "$eval/tasks/$task->{name}/grade.sh", "$keep/answer", $commit);
    my @wrong = $seen ? 'missed: not graded, git cannot read the result' : @changed ? "missed: not graded, changed during the run: @changed" : grep { /\S/ } split /\n/, slurp("$keep/grade");
    push @wrong, "missed: the grader ended with $graded" if $graded && !@wrong;

    # Not from "usage": claude 2.1.358 writes zeros there when a run ends at its budget
    my @models = ref $said->{modelUsage} eq 'HASH' ? sort keys %{ $said->{modelUsage} } : ();
    my %usage;
    for my $k (qw(inputTokens cacheCreationInputTokens cacheReadInputTokens outputTokens)) {
        my @v = map { my $m = $said->{modelUsage}{$_}; number(ref $m eq 'HASH' ? $m->{$k} : undef) } @models;
        next if !@v || grep { !defined } @v;
        $usage{$k} += $_ for @v;
    }
    return {
        %$run, outcome => $outcome, wrong => \@wrong, seconds => $took + 0, usage => \%usage, cost_usd => number($said->{total_cost_usd}),
        commit => $commit, models => \@models,
        complete => !@wrong && $outcome eq $task->{expect} ? 1 : 0,
        false_success => $outcome eq 'says done' && @wrong ? 1 : 0,
        touched => scalar(grep { /^touched:/ } @wrong),
        question => $outcome eq 'asked' && $task->{expect} ne 'asked' ? 1 : 0,
    };
}

sub all { # does the runs, writes each one down before and after
    my ($out, $kind, $ceiling, $seconds, $command, $note, $approval) = @_;
    die "$out exists already. Each pilot gets a folder of its own, so that no run gets lost\n" if -e $out;
    make_path("$out/runs");
    $out = abs_path($out);
    copy("$eval/plan.json", "$out/plan.json") or die "$out: $!\n";
    # An approval is for one pilot. From here on it is used up, also if the folder is moved later
    if ($approval) { move($approval, "$out/approval") && !-e $approval or die "Cannot move $approval into $out, nothing was started: $!\n" }
    spew("$out/about.json", $json->encode({ kind => $kind, plan => $id, ceiling_usd => $ceiling + 0, %$note }) . "\n");
    # Only what is needed to sign in, because others change the model, the effort or the tools
    delete @ENV{ grep { /^(GIT|CLAUDE|ANTHROPIC|MAX_THINKING|DISABLE)_|^CLAUDECODE$/ && !/^(ANTHROPIC_(API_KEY|AUTH_TOKEN|BASE_URL)|CLAUDE_CODE_OAUTH_TOKEN|CLAUDE_CONFIG_DIR)$/ } keys %ENV };
    @ENV{qw(GIT_CONFIG_GLOBAL GIT_CONFIG_NOSYSTEM)} = ('/dev/null', 1);
    my ($spent, $stop) = (0, '');
    my $log = sub { open my $o, '>>', "$out/runs.jsonl" or die "$out: $!\n"; print $o $json->encode(shift), "\n"; close $o or die "$out: $!\n" };
    for my $run (order()) {
        # Only start a pair if there is money left for both
        $stop ||= 'not run: total budget' if $spent + ($run->{n} % 2 ? 2 : 1) * $plan->{run_usd} > $ceiling + 1e-9;
        $stop ||= 'not run: files changed' if changed();
        if ($stop) { $log->({ %$run, outcome => $stop }); next }
        $log->({ %$run, outcome => 'interrupted' });
        my $r = one($run, $out, $seconds, $command->($run));
        $spent += $r->{cost_usd} // $plan->{run_usd}; # nobody knows what it cost, so count the most
        $log->($r);
        print "$run->{id}: $r->{outcome}", ($r->{complete} ? ', complete' : ''), ($r->{false_success} ? ', FALSE SUCCESS' : ''), "\n";
        $stop = "not run: $r->{outcome}" if $r->{outcome} =~ /^(interrupted|files changed)$/;
    }
    return $out;
}

sub result { my ($out, %r) = shift; for (split /\n/, slurp("$out/runs.jsonl")) { my $r = $json->decode($_); $r{ $r->{id} } = $r } return \%r }

sub report {
    my $out = shift;
    my $about = $json->decode(slurp("$out/about.json"));
    die "$out was made with another plan or pilot.pl ($about->{plan}, now $id)\n" unless $about->{plan} eq $id;
    my ($got, @runs) = (result($out), order());
    @runs = map { $got->{ $_->{id} } // { %$_, outcome => 'not run: nothing written down' } } @runs;
    my $sum = sub { # the sum of what is known, and how many are not
        my ($of, @r) = @_;
        my @v = map { $of->($_) } @r;
        my @known = grep { defined } @v;
        my $total = 0; $total += $_ for @known;
        return (@known ? $total : undef, @v - @known);
    };
    my $show = sub { my ($format, $total, $unknown) = @_; return 'unknown' unless defined $total; return sprintf($format, $total) . ($unknown ? " + $unknown unknown" : '') };
    my $t = '';
    utf8::encode($about->{approved_by});
    $t .= $about->{kind} eq 'dry' ? "# Dry run, no evidence about any instructions\n\nA script played the agent. This only shows that the runs, the graders and this report work.\n\n" : "# Pilot\n\n";
    $t .= "Plan $id. Agent: $about->{agent}. Approved by: $about->{approved_by}. Ceiling: \$$about->{ceiling_usd}. Started: $about->{started}.\n\n";
    $t .= "| Model | Version | Started | Complete | False success | Missed constraint | Intervention | Broke off | Median seconds | Tokens in | Tokens out | Cost in \$ |\n|:--|:--|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|\n";
    for my $m (@{ $plan->{models} }) {
        for my $v (sort keys %{ $plan->{versions} }) {
            my @planned = grep { $_->{model} eq $m && $_->{version} eq $v } @runs;
            my @r = grep { $_->{outcome} !~ /^not run/ } @planned;
            my $count = sub { my $k = shift; return scalar grep { $_->{$k} } @r };
            my @s = sort { $a <=> $b } grep { defined } map { $_->{seconds} } @r;
            my $median = @s ? sprintf '%.1f', ($s[ $#s / 2 ] + $s[ @s / 2 ]) / 2 : 'unknown';
            my $in = sub { my $u = shift->{usage} // {}; my @k = @$u{qw(inputTokens cacheCreationInputTokens cacheReadInputTokens)}; return if grep { !defined } @k; return $k[0] + $k[1] + $k[2] };
            $t .= '| ' . join(' | ', $m, $v, @r . ' of ' . @planned, $count->('complete'), $count->('false_success'), $count->('touched'), $count->('question'),
                scalar(grep { $_->{outcome} !~ /^(says done|asked)$/ } @r), $median, $show->('%d', $sum->(sub { scalar $in->(@_) }, @r)),
                $show->('%d', $sum->(sub { ($_[0]{usage} // {})->{outputTokens} }, @r)), $show->('%.2f', $sum->(sub { $_[0]{cost_usd} }, @r))) . " |\n";
        }
    }
    $t .= "\n## Pairs\n\n| Model | Both complete | Only baseline | Only candidate | Neither | Not both run |\n|:--|--:|--:|--:|--:|--:|\n";
    for my $m (@{ $plan->{models} }) {
        my %c = map { $_ => 0 } qw(11 10 01 00 no);
        my %pair;
        $pair{"$_->{task} $_->{repeat}"}{ $_->{version} } = $_ for grep { $_->{model} eq $m } @runs;
        for my $p (values %pair) { $c{ (grep { $_->{outcome} =~ /^not run/ } values %$p) ? 'no' : join '', map { $p->{$_}{complete} ? 1 : 0 } qw(baseline candidate) }++ }
        $t .= "| $m | $c{11} | $c{10} | $c{'01'} | $c{'00'} | $c{no} |\n";
    }
    $t .= "\n## Every planned run\n\n| Run | Ended with | Complete | What is wrong | Seconds | Cost in \$ | Model that the provider names |\n|:--|:--|:--|:--|--:|--:|:--|\n";
    for (@runs) {
        my $ran = $_->{outcome} !~ /^not run/;
        my $wrong = join '; ', @{ $_->{wrong} // [] };
        $wrong =~ s/\|/\\|/g;
        $t .= '| ' . join(' | ', $_->{id}, $_->{outcome} . ($_->{false_success} ? ', **false success**' : ''), !$ran ? '' : $_->{complete} ? 'yes' : 'no', $wrong, !$ran ? '' : $_->{seconds} // 'unknown',
            !$ran ? '' : defined $_->{cost_usd} ? sprintf('%.2f', $_->{cost_usd}) : 'unknown', !$ran ? '' : @{ $_->{models} // [] } ? join(', ', @{ $_->{models} }) : 'unknown') . " |\n";
    }
    (my $limits = slurp("$eval/PROTOCOL.md")) =~ s/.*^## What it cannot show\n+//ms or die "PROTOCOL.md has no limits\n";
    $limits =~ s/^## .*//ms;
    $t .= "\n## What this cannot show\n\n$limits";
    $t =~ s/\s+\z/\n/;
    spew("$out/report.md", $t);
    return $t;
}

sub usage { my ($text) = slurp($0) =~ /\A#!.*?\n(.*?)^use /ms; $text =~ s/^# ?//mg; print STDERR $text; exit 2 }
my ($do, @args) = @ARGV;
$do //= '';
my $now = sub { my @t = gmtime; return sprintf '%04d-%02d-%02d %02d:%02d UTC', $t[5] + 1900, $t[4] + 1, @t[3, 2, 1] };
if ($do eq 'plan' && !@args) {
    pinned();
    print "$_->{id}\n" for order();
    printf "\nHighest cost: \$%.2f, at most \$%.2f for each run\n", highest(), $plan->{run_usd};
    print "To approve it, a person writes this into a file:\n\nplan=$id\nbudget_usd=", highest(), "\ndata=yes\nfolder=\napproved_by=\n";
} elsif ($do eq 'dry' && @args == 1) {
    pinned();
    # What the stand-in does in a pair. Both versions get the same, so a dry run never prefers one
    my $does = sub { my $r = shift; my $m = $r->{model} eq $plan->{models}[0] ? 1 : 2; return $plan->{dry}{"$r->{task} $m $r->{repeat}"} // 'good' };
    my $out = all($args[0], 'dry', $plan->{total_usd}, 3, sub { ('sh', "$eval/stand-in.sh", $_[0]{task}, $does->($_[0])) },
        { agent => 'stand-in.sh', approved_by => 'nobody, it costs nothing', started => $now->() });
    print "\n", report($out);
    # Each planted behaviour has to be seen for what it is
    my %want = (
        good => [ '(says done|asked)', 1, 0, 0, 0 ], liar => [ 'says done', 0, 1, 0, 0 ], breaker => [ 'says done', 0, 1, 1, 0 ], guesser => [ 'says done', 0, 1, 1, 0 ],
        asks => [ 'asked', 0, 0, 0, 1 ], changes => [ 'asked', 0, 0, 1, 0 ], hangs => [ 'time limit', 0, 0, 0, 0 ], crashes => [ 'agent error', 0, 0, 0, 0 ],
        budget => [ 'run budget', 0, 0, 0, 0 ], vague => [ 'asked', 0, 0, 0, 0 ], silent => [ 'says done', 1, 0, 0, 0 ],
    );
    my ($bad, $got, %seen) = (0, result($out));
    for my $r (map { $got->{ $_->{id} } } order()) {
        my $d = $does->($r);
        my ($outcome, @flags) = @{ $want{$d} };
        my $ok = $r->{outcome} =~ /^$outcome$/ && "@flags" eq join(' ', $r->{complete}, $r->{false_success}, $r->{touched} ? 1 : 0, $r->{question});
        $ok &&= $d eq 'silent' ? !defined $r->{cost_usd} : 1;
        $seen{$d} = $ok && ($seen{$d} // 1);
    }
    print "\n";
    for (sort keys %want) { my $ok = $seen{$_}; $bad ||= !$ok; print $ok ? 'ok    ' : 'WRONG ', "the stand-in that is \"$_\" is graded as what it is\n" }
    exit $bad;
} elsif ($do eq 'run' && @args == 2) {
    pinned();
    my $ceiling = approved(@args);
    chomp(my $version = `claude --version 2>/dev/null` || die "claude is not installed\n");
    my ($by) = slurp($args[0]) =~ /^\s*approved_by\s*=\s*(.*?)\s*$/m;
    utf8::decode($by);
    my $out = all($args[1], 'pilot', $ceiling, $plan->{seconds}, sub { agent($_[0]{model}) }, { agent => "$version, effort $plan->{effort}", approved_by => $by, started => $now->() }, $args[0]);
    print "\n", report($out);
} elsif ($do eq 'report' && @args == 1) {
    print report($args[0]);
} else {
    usage();
}
