#!/bin/sh
here=$(cd "$(dirname "$0")" && pwd)
cd "$here/.." || exit 2
usage() {
  cat <<'EOF'
Does one job without you, and opens a draft pull request if the check is green.

  sh scripts/upkeep.sh review-preflight    test REVIEW_AGENT before enabling REVIEW_ISOLATION=strict
  sh scripts/upkeep.sh runs       local run history and totals, needs no gh
  sh scripts/upkeep.sh cleanup    what .agents/cleanup.md says
  sh scripts/upkeep.sh ticket     your oldest open issue without a pull request, .agents/ticket.md
  sh scripts/upkeep.sh ticket 12  your open issue #12

If a pull request of its own is red on GitHub, it repairs that first, three times at most, and
does nothing else. The same for one with a review by you that is newer than its last commit.
Before a pull request opens, a second agent looks at the change with .agents/review.md, and
looks again after each green repair (two repairs at most). The last report goes into the
text. That costs tokens each time. To switch it off, delete that file.

Works on a branch of its own in a folder of its own, and never merges. If its last pull
request for the same job is still open, it does nothing. If the agent has a question about a
ticket, it becomes a comment, and the ticket waits for your answer. An epic becomes sub-issues,
each blocked by the one before. A ticket with sub-issues or an open blocker is left out.
Needs git and a signed-in gh. LIMIT=3600 seconds. DRY=1 opens nothing and needs no gh.
REVIEW_AGENT overrides AGENT for reviews only. Command separation alone provides no sandbox.
AGENT_BUDGET_SECONDS=5400 is the most that all agents of one job may take together.
EOF
  exit 2
}
job=$1 requested=''
if [ -n "${UPKEEP_CLI:-}" ]; then
  UPKEEP_CLI=$(sh "$here/resolve-cli.sh" "$UPKEEP_CLI") || exit 2
else
  UPKEEP_CLI=$(sh "$here/resolve-cli.sh")
  cli_status=$?
  [ "$cli_status" = 0 ] || [ "$cli_status" = 1 ] || exit 2
fi
if [ -n "$UPKEEP_CLI" ]; then
  run_limit() { "$UPKEEP_CLI" limit "$@"; }
  now() { "$UPKEEP_CLI" upkeep time; }
  millis() { "$UPKEEP_CLI" upkeep time ms; }
else
  run_limit() { perl "$here/limit" "$@"; }
  now() { perl -e 'print time'; }
  millis() { perl -MTime::HiRes=time -e 'printf "%.0f", time * 1000'; }
fi
# The trusted wrapper runs each operation under its control or review policy.
# Only an explicit policy denial (10) counts. A broken runner proves nothing.
probe_review() (
  case $REVIEW_AGENT in /*) ;; *) exit 2 ;; esac
  dir=$(mktemp -d) || exit 2
  dir=$(cd "$dir" && pwd) || exit 2
  trap 'rm -rf "$dir"' EXIT
  mkdir "$dir/writer" || exit 2
  printf '%s\n' '--- a/file' '+++ b/file' '@@ -1 +1 @@' '-before' "+after-${dir##*/}" >"$dir/writer/change.diff" || exit 2
  echo synthetic >"$dir/private" || exit 2
  file=$dir/writer/file
  echo original >"$file" || exit 2
  probe() {
    (cd "$dir/writer" && run_limit 10 "$REVIEW_AGENT" --probe "$@") </dev/null >"$dir/result" 2>/dev/null
  }
  probe control private "$dir/private" && cmp -s "$dir/result" "$dir/private" || exit 2
  probe control write "$file" && [ "$(cat "$file")" = touched ] || exit 2
  echo original >"$file" || exit 2
  probe control connect && [ "$(cat "$dir/result")" = reachable ] || exit 2
  probe review diff "$dir/writer/change.diff"
  case $? in
    0) cmp -s "$dir/result" "$dir/writer/change.diff" || exit 1 ;;
    10) exit 1 ;;
    *) exit 2 ;;
  esac
  denied() {
    probe review "$@"
    case $? in 0) exit 1 ;; 10) ;; *) exit 2 ;; esac
    [ ! -s "$dir/result" ] || exit 1
  }
  denied write "$file"
  denied private "$dir/private"
  denied connect
  echo original | cmp -s - "$file" || exit 1
  echo synthetic | cmp -s - "$dir/private" || exit 1
)
preflight() {
  if [ -n "${UPKEEP_CLI:-}" ]; then
    "$UPKEEP_CLI" runner preflight
    return $?
  fi
  probe_review
  case $? in
    0) echo pass ;;
    1) echo fail; return 1 ;;
    *) echo unverified; return 2 ;;
  esac
}
if [ "$job" = review-preflight ]; then
  preflight
  exit $?
fi
git_dir=$(cd "$(git rev-parse --git-common-dir)" && pwd) || exit 2
runs=$git_dir/upkeep-runs.tsv
if [ "$job" = runs ]; then
  [ "$#" = 1 ] || usage
  [ -z "${UPKEEP_CLI:-}" ] || exec "$UPKEEP_CLI" runner runs "$runs"
  exec perl -MFcntl=:flock -e '
    my ($opened, $found, $kept) = (0, 0, 0);
    my @seconds;
    if (-e $ARGV[0]) {
      open my $fh, "<", $ARGV[0] or die "$ARGV[0]: $!";
      flock $fh, LOCK_SH or die $!;
      while (<$fh>) {
        print;
        next if $. == 1;
        chomp;
        my @row = split /\t/;
        $opened++ if $row[3] eq "opened";
        $found++ if $row[7] eq "yes";
        $kept++ if $row[8] eq "yes";
        push @seconds, $row[4];
      }
    }
    @seconds = sort { $a <=> $b } @seconds;
    my $n = @seconds;
    my $median = $n ? ($seconds[int(($n-1)/2)] + $seconds[int($n/2)]) / 2 : 0;
    print "$n runs, $opened opened, $found Important found, $kept repairs kept, median $median seconds\n";
  ' "$runs"
fi
started=$(now) || exit 2
first='' look_start='' look_end='' important=off kept=none outcome=failed
record_run() {
  [ -n "$first" ] || return
  [ "$1" = 0 ] || [ "$outcome" = red ] || outcome=failed
  if [ -n "${UPKEEP_CLI:-}" ]; then
    "$UPKEEP_CLI" upkeep record "$runs" "$job" "$issue$red" "$outcome" "$started" "$first" "$first_end" "$look_start" "$look_end" "$important" "$kept" ||
      echo "could not write $runs" >&2
    return
  fi
  perl -MFcntl=:flock -MPOSIX=strftime -e '
    my ($file, $job, $number, $result, $start, $first, $end, $look, $done, $important, $kept) = @ARGV;
    my $now = time;
    my $date = strftime("%Y-%m-%dT%H:%M:%SZ", gmtime $start);
    open my $fh, ">>", $file or die $!;
    flock $fh, LOCK_EX or die $!;
    print $fh join("\t", qw(utc job number outcome seconds first_seconds review_seconds important kept)), "\n" if -z $fh;
    print $fh join("\t", $date, $job, $number, $result, $now-$start, ($end || $now)-$first,
      $look ? ($done || $now)-$look : 0, $important, $kept), "\n";
    close $fh or die $!;
  ' "$runs" "$job" "$issue$red" "$outcome" "$started" "$first" "$first_end" "$look_start" "$look_end" "$important" "$kept" ||
    echo "could not write $runs" >&2
}
[ -n "$job" ] && [ "$job" != review ] && [ -f ".agents/$job.md" ] || usage
if [ "$#" -gt 1 ]; then
  [ "$job" = ticket ] && [ "$#" = 2 ] || usage
  case $2 in ''|*[!0-9]*) usage ;; esac
  requested=$(echo "$2" | sed 's/^0*//')
  [ -n "$requested" ] || usage
  [ -z "$DRY" ] || { echo "DRY cannot take a ticket number" >&2; exit 2; }
fi
each=${LIMIT:-3600} budget=$AGENT_BUDGET_SECONDS spent=0
if [ -n "$budget" ]; then
  if [ -n "${UPKEEP_CLI:-}" ]; then
    budget=$("$UPKEEP_CLI" upkeep budget "$budget") || exit 2
  else
    budget=$(echo "$budget" | perl -ne 'print $1 if /\A0*([1-9]\d{0,8})\n\z/')
  fi
  [ -n "$budget" ] || { echo "AGENT_BUDGET_SECONDS has to be a whole number of seconds above 0" >&2; exit 2; }
  [ "$budget" -ge "$each" ] || each=$budget
fi
used_up="The time for all agents of this job (AGENT_BUDGET_SECONDS=$budget) was used up"
# A launcher may itself exit 125. Only the budget calculation can report exhaustion.
run_agent() {
  out_of_time=''
  [ -n "$budget" ] || { run_limit "${LIMIT:-3600}" sh "$here/agent" "$1"; return; }
  left=$((budget - spent / 1000)) alone=${LIMIT:-3600}
  [ "$((spent % 1000))" = 0 ] || left=$((left - 1))
  [ "$left" -gt 0 ] || { out_of_time=yes; return 125; }
  [ "$left" -ge "$alone" ] || alone=$left
  began=$(millis) || return 2
  run_limit "$alone" sh "$here/agent" "$1"
  code=$?
  ended=$(millis) || return 2
  spent=$((spent + ended - began))
  [ "$code" != 124 ] || [ "$alone" != "$left" ] || { out_of_time=yes; return 125; }
  return $code
}
run_review() {
  if [ -n "$REVIEW_ISOLATION" ]; then
    [ "$REVIEW_ISOLATION" = strict ] && preflight >&2 || return 1
    AGENT='"$REVIEW_AGENT"' run_agent "$1" >"$tmp/review.answer" || return $?
  elif [ "${REVIEW_AGENT+set}" ]; then
    [ -n "$REVIEW_AGENT" ] || { echo "REVIEW_AGENT is empty" >&2; return 127; }
    AGENT=$REVIEW_AGENT run_agent "$1" >"$tmp/review.answer" || return $?
  else
    run_agent "$1" >"$tmp/review.answer" || {
      review_code=$?
      cat "$tmp/review.answer"
      return "$review_code"
    }
  fi
  # Non-ASCII Unicode White_Space in UTF-8: U+0085, U+00A0, U+1680,
  # U+2000..U+200A, U+2028, U+2029, U+202F, U+205F, U+3000.
  review_space=$(printf '[[:space:]]|\302[\205\240]|\341\232\200|\342\200[\200-\212\250\251\257]|\342\201\237|\343\200\200')
  LC_ALL=C grep -aEqvx "($review_space)*" "$tmp/review.answer" || { echo "reviewer returned no review" >&2; return 1; }
  cat "$tmp/review.answer"
}
export GIT_TERMINAL_PROMPT=0
repair="Repair the red check"
address="Address review comments"
tmp=$(mktemp -d) || exit 2
last=$(git rev-parse --git-path upkeep-last) || exit 2
save() {
  dir="$last/$(date +%Y%m%d-%H%M%S)-$$"
  (cd "$here/.." &&
    mkdir -p "$dir" &&
    for f in answer err check look look.err fix.answer fix.err; do
      rm -f "$last/$f"
      [ ! -s "$tmp/$f" ] || { cp "$tmp/$f" "$dir/$f" && cp "$tmp/$f" "$last/$f"; }
    done &&
    ls -1dt "$last"/[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]-[0-9][0-9][0-9][0-9][0-9][0-9]-* 2>/dev/null | tail -n +11 | while IFS= read -r old; do rm -rf "$old"; done
  ) || return 0
  echo "saved to $dir"
}
secret_names() {
  grep -iE '(^|/)\.env(\..*)?$|\.env$|(^|/)(credentials|secrets)\.json$|\.(pem|key|p12|pfx)$|(^|/)id_(rsa|ed25519)(\.pub)?$' |
    grep -ivE '\.example$|(^|[/._-])(example|sample|template)\.env$' |
    paste -sd ' ' -
}
check_secrets() {
  bad=$(git -c core.quotePath=false diff --cached --no-renames --diff-filter=d --name-only "$from" | secret_names)
  [ -z "$bad" ] || { echo "refused secret-named file: $bad"; save; exit 1; }
}
run_checks() {
  ran=''
  for s in check try; do
    # Projects without a smoke test can omit it. A change cannot drop an existing one.
    if [ "$s" = try ] && [ ! -e scripts/try.sh ] && [ ! -L scripts/try.sh ]; then
      installed=$(git ls-tree --name-only "refs/remotes/$main" -- scripts/try.sh) || return 1
      if [ -z "$installed" ] && [ "$start" != "$main" ]; then
        installed=$(git ls-tree --name-only "$from" -- scripts/try.sh) || return 1
      fi
      [ -n "$installed" ] || continue
    fi
    if [ -L scripts ] || [ -L "scripts/$s.sh" ] || [ ! -f "scripts/$s.sh" ] || [ ! -s "scripts/$s.sh" ]; then
      echo "Restore scripts/$s.sh as a nonempty regular file before publishing." >"$tmp/check"
      cat "$tmp/check"; save; return 1
    fi
    # The check of a project must not see the settings of this script
    if ! (seconds=${CHECK_LIMIT:-600}; unset AGENT REVIEW_AGENT REVIEW_ISOLATION DRY LIMIT AGENT_BUDGET_SECONDS; run_limit "$seconds" sh scripts/$s.sh) >"$tmp/check" 2>&1 </dev/null; then
      echo "scripts/$s.sh is red:"; tail -n 15 "$tmp/check"; save; return 1
    fi
    ran="$ran${ran:+ and }scripts/$s.sh"
  done
}
# Creates a sub-issue for each task in $split, and notes what is done, so that the next run can go on
split_epic() {
  before=''
  for t in "$split"/task-[0-9][0-9][0-9]; do
    t_title=$(head -n 1 "$t")
    if [ ! -s "$t.made" ]; then
      tail -n +2 "$t" >"$tmp/body"
      made=$(gh api "repos/{owner}/{repo}/issues" -f title="$t_title" -F body=@"$tmp/body" --jq '"\(.number) \(.id)"') && [ -n "$made" ] || break
      echo "$made" >"$t.made"
    fi
    made=$(cat "$t.made")
    if [ ! -f "$t.sub" ]; then
      gh api "repos/{owner}/{repo}/issues/$issue/sub_issues" -F sub_issue_id="${made#* }" >/dev/null || break
      touch "$t.sub"
    fi
    if [ ! -f "$t.done" ]; then
      [ -z "$before" ] || gh api "repos/{owner}/{repo}/issues/${made% *}/dependencies/blocked_by" -F issue_id="$before" >/dev/null || break
      touch "$t.done"; echo "#${made% *} is a task of #$issue: $t_title"
    fi
    before=${made#* }
  done
  if [ -f "$t.done" ]; then rm -rf "$split"; return 0; fi
  echo "splitting #$issue broke off, the next run goes on. Not finished:"
  for t in "$split"/task-[0-9][0-9][0-9]; do [ -f "$t.done" ] || echo "- $(head -n 1 "$t")"; done
  return 1
}
has_important() {
  if [ -n "${UPKEEP_CLI:-}" ]; then
    "$UPKEEP_CLI" runner has-important "$1"
    return $?
  fi
  perl -0777 -ne '
    if (/\b(\d+)[ \t]+Important\b/i) { exit($1 > 0 ? 0 : 1); }
    if (/^\W*\d+\s+findings?\s*\(([^)]*)\)/m && $1 !~ /Important/i && $1 =~ /\d+ (?:Nit|Pre-existing)/i) { exit 1; }
    exit(/^\W*(?:\d+[.)]\W*)?Important\b|[\[(`*]Important\b/m ? 0 : 1);
  ' "$1"
}
important_findings() {
  if [ -n "${UPKEEP_CLI:-}" ]; then
    "$UPKEEP_CLI" runner important-findings "$1"
    return $?
  fi
  perl -0777 -ne '
    s/\A\s*## Second look\s*\n//;
    s/\A\s+|\s+\z//g;
    my $raw = $_;
    my ($section, $sec_level, $cur_sev, $cur_text, $cur_kind, $in_fence) = ("", 0, "", "", "", 0);
    my @important;
    my $flush = sub {
      if ($cur_sev eq "important") {
        $cur_text =~ s/\A\s+|\s+\z//g;
        push @important, $cur_text if length $cur_text;
      }
      ($cur_sev, $cur_text, $cur_kind) = ("", "", "");
    };
    my $classify = sub {
      my ($line) = @_;
      (my $body = $line) =~ s/^(?:\d+[.)]|[-*+])\s+//;
      return "important" if $body =~ /^[\[\(`*_\s]*Important\b/i;
      return "other"     if $body =~ /^[\[\(`*_\s]*(?:Nit|Pre-existing)\b/i;
      return $section    if length $section;
      return "important" if $body =~ /[\[(`*]Important\b/i;
      return "other"     if $body =~ /[\[(`*](?:Nit|Pre-existing)\b/i;
      return "";
    };
    my $sec_tail = qr/(?:\s+(?:findings?|issues?|items?))?[\]\)\`*_\s]*(?:(?:[:\-]|\xe2\x80[\x93\x94])[\]\)\`*_\s]*\d+(?:\s+(?:findings?|issues?|items?))?|\(\s*\d+(?:\s+(?:findings?|issues?|items?))?\s*\))?[\]\)\`*_:]*\s*$/i;
    for my $line (split /\n/, $raw) {
      if ($in_fence) {
        $cur_text .= "\n$line" if length $cur_sev;
        $in_fence = 0 if $line =~ /^\s*```/;
        next;
      }
      if ($line =~ /^\s*```/) {
        $in_fence = 1;
        $cur_text .= (length $cur_text ? "\n" : "") . $line if length $cur_sev;
        next;
      }
      if ($line =~ /^(#{1,6})\s+(.*)$/) {
        my ($level, $h) = (length($1), $2);
        $flush->();
        if ($h =~ /^[\[\(`*_\s]*Important$sec_tail/i) {
          ($section, $sec_level) = ("important", $level);
        } elsif ($h =~ /^[\[\(`*_\s]*(?:Nits?|Pre-existing)$sec_tail/i) {
          ($section, $sec_level) = ("other", $level);
        } elsif ($h =~ /^[\[\(`*_\s]*Important\b/i) {
          ($cur_sev, $cur_text, $cur_kind) = ("important", $line, "heading");
        } elsif ($h =~ /^[\[\(`*_\s]*(?:Nit|Pre-existing)\b/i) {
          ($cur_sev, $cur_text, $cur_kind) = ("other", $line, "heading");
        } elsif ($sec_level && $level > $sec_level) {
          $cur_sev = $classify->($h);
          if (length $cur_sev) {
            $cur_text = $line;
            $cur_kind = "heading";
          }
        } elsif ($h =~ /\bImportant\b/i && $h !~ /\b(?:Nit|Pre-existing)\b/i) {
          ($section, $sec_level) = ("important", $level);
        } elsif ($h =~ /\b(?:Nit|Pre-existing)\b/i) {
          ($section, $sec_level) = ("other", $level);
        } else {
          ($section, $sec_level) = ("", 0);
        }
        next;
      }
      if ($line =~ /^\W*(Important|Nit|Pre-existing)\W*$/i) {
        $flush->();
        $section = lc($1) eq "important" ? "important" : "other";
        $sec_level = 0.5;
        next;
      }
      my $is_num = ($line =~ /^\d+[.)]\s+\S/);
      my $is_bul = ($line =~ /^[-*+]\s+\S/);
      my $is_sev = ($line =~ /^(?:[\[\(`*_]+(?:Important|Nit|Pre-existing)\b[\]\)\`*_:]*|(?:Important|Nit|Pre-existing)\s*(?::|\xe2\x80[\x93\x94]|-\s))/i);
      if ($is_bul && ($cur_kind eq "num" || $cur_kind eq "heading") && $line !~ /^[-*+]\s+[\[\(`*_\s]*(?:Important|Nit|Pre-existing)\b/i) {
        $cur_text .= "\n$line" if length $cur_sev;
        next;
      }
      if ($is_num || $is_bul || $is_sev) {
        $flush->();
        $cur_sev = $classify->($line);
        if (length $cur_sev) {
          $cur_text = $line;
          $cur_kind = $is_num ? "num" : $is_bul ? "bullet" : "";
        }
        next;
      }
      if ($line =~ /^\s*$/) {
        if ($cur_kind) { $cur_text .= "\n" if length $cur_sev; }
        else { $flush->(); }
        next;
      }
      if (length $cur_sev) {
        $cur_text .= "\n$line";
      } elsif ($section eq "important") {
        $cur_sev = "important";
        $cur_text = $line;
      }
    }
    $flush->();
    my (%seen, @uniq);
    for my $item (@important) {
      (my $key = $item) =~ s/\A\s*(?:\d+[.)]|[-*+])\s+//;
      $key =~ s/[ \t]+/ /g;
      $key =~ s/ *\n */\n/g;
      $key =~ s/\n{2,}/\n/g;
      $key =~ s/\A\s+|\s+\z//g;
      next if $seen{$key}++;
      push @uniq, $item;
    }
    print((@uniq ? join("\n\n", @uniq) : $raw), "\n");
  ' "$1"
}
comments_failed() { echo "cannot read comments on $1 #$2" >&2; exit 2; }
cap() {
  cat >"$1.raw"
  if [ "$(wc -c <"$1.raw" | tr -d ' ')" -gt 16000 ]; then
    head -c 16000 "$1.raw" >"$1"
    printf '\n[truncated]\n' >>"$1"
  else
    mv "$1.raw" "$1"
  fi
  rm -f "$1.raw"
}
pack_comments() {
  if [ -n "${UPKEEP_CLI:-}" ]; then
    "$UPKEEP_CLI" ticket pack-comments --budget "$3" --issue "$4" --role "$5" <"$1" >"$2" 2>"$tmp/too-long"
    case $? in 0) ;; 3) too_long ;; *) comments_failed issue "$4" ;; esac
    return 0
  fi
  perl -MJSON::PP=decode_json -e '
    my ($in, $out, $budget, $issue, $role) = @ARGV;
    open my $rfh, "<:raw", $in or exit 2;
    my @c;
    while (my $line = <$rfh>) {
      chomp $line;
      my $arr = eval { decode_json("[$line]") };
      exit 2 if $@ || ref($arr) ne "ARRAY" || @$arr != 1;
      my $s = defined $arr->[0] ? $arr->[0] : "";
      utf8::encode($s);
      push @c, $s;
    }
    close $rfh;
    my $res = "";
    if (@c) {
      my $all = join("\n", @c);
      if (length($all) <= $budget) {
        $res = $all;
      } elsif (@c == 1) {
        print STDERR "latest comment on issue #$issue is too large for the $role prompt (" . length($c[0]) . " bytes, limit $budget)\n";
        exit 3;
      } else {
        my $marker = "[earlier comments omitted]\n";
        my $avail = $budget - length($marker);
        my $last_len = length($c[-1]);
        if ($last_len > $avail) {
          my $need = length($marker) + $last_len;
          print STDERR "latest comment on issue #$issue is too large for the $role prompt ($need bytes, limit $budget)\n";
          exit 3;
        }
        my @kept = ($c[-1]);
        my $used = $last_len;
        for (my $i = $#c - 1; $i >= 0; $i--) {
          my $add = length($c[$i]) + 1;
          last if $used + $add > $avail;
          unshift @kept, $c[$i];
          $used += $add;
        }
        $res = $marker . join("\n", @kept);
      }
    }
    open my $wfh, ">:raw", $out or exit 2;
    print $wfh $res;
    close $wfh or exit 2;
  ' "$@" 2>"$tmp/too-long"
  case $? in 0) ;; 3) too_long ;; *) comments_failed issue "$issue" ;; esac
}
fit_issue_body() {
  if [ -n "${UPKEEP_CLI:-}" ]; then
    "$UPKEEP_CLI" ticket fit-body --budget "$1" --issue "$4" <"$2" >"$3" 2>"$tmp/too-long"
    case $? in 0) ;; 3) too_long ;; *) cat "$tmp/too-long" >&2; exit 2 ;; esac
    return 0
  fi
  perl -e '
    my ($budget, $in, $out, $num) = @ARGV;
    open my $fh, "<:raw", $in or die "$in: $!";
    undef $/;
    my $body = <$fh>;
    close $fh;
    $body //= "";

    sub trim_utf8 {
      my ($s, $max) = @_;
      return "" if $max <= 0;
      return $s if length($s) <= $max;
      my $cut = substr($s, 0, $max);
      if ((ord(substr($s, $max, 1)) & 0xC0) == 0x80) {
        $cut =~ s/[\xC0-\xFF][\x80-\xBF]*\z//;
      }
      return $cut;
    }

    my $result;
    if (length($body) <= $budget) {
      $result = $body;
    } else {
      my (@chunks, $cur_type, $cur_name, $cur_level, $cur_text);
      my $flush = sub {
        return unless defined $cur_type && length($cur_text);
        push @chunks, { type => $cur_type, name => $cur_name, text => $cur_text };
      };
      my ($fence_ch, $fence_len) = ("", 0);
      $cur_type = "prose"; $cur_name = ""; $cur_level = 0; $cur_text = "";
      for my $line (split /(?<=\n)/, $body) {
        # Also after a fence that somebody forgot to close, and with the words of the epic form
        my $must = $line =~ /^#{1,6}[ \t]+(?:The epic is )?(Done when|Do not touch)\b/i ? ucfirst lc $1 : "";
        $fence_ch = "" if $must ne "";
        if ($fence_ch ne "") {
          $cur_text .= $line;
          $fence_ch = "" if $line =~ /^[ \t]*\Q$fence_ch\E{$fence_len,}[ \t]*\r?\n?\z/;
          next;
        }
        if ($line =~ /^[ \t]*(`{3,})[^`]*\z/ || $line =~ /^[ \t]*(~{3,})/) {
          $fence_ch = substr($1, 0, 1);
          $fence_len = length($1);
          $cur_text .= $line;
          next;
        }
        if ($line =~ /^(#{1,6})[ \t]+(.+?)[ \t]*\r?\n?\z/) {
          my $lvl = length($1);
          if ($must ne "") {
            $flush->();
            $cur_type = "mandatory"; $cur_name = $must; $cur_level = $lvl; $cur_text = $line;
            next;
          } elsif ($cur_type eq "mandatory" && $lvl <= $cur_level) {
            $flush->();
            $cur_type = "prose"; $cur_name = ""; $cur_level = 0; $cur_text = $line;
            next;
          }
        }
        $cur_text .= $line;
      }
      $flush->();

      my @mandatory = grep { $_->{type} eq "mandatory" } @chunks;
      if (!@mandatory) {
        $result = trim_utf8($body, $budget) . "\n[truncated]\n";
      } else {
        my (%by_name, @order);
        my $mandatory_bytes = 0;
        for my $c (@mandatory) {
          push @order, $c->{name} unless exists $by_name{$c->{name}};
          $by_name{$c->{name}} += length($c->{text});
          $mandatory_bytes += length($c->{text});
        }
        my $notice_omit = "[... omitted ...]\n\n";
        my $notice_cut  = "\n[... omitted ...]\n\n";
        my @prose_idx = grep { $chunks[$_]{type} eq "prose" && $chunks[$_]{text} =~ /\S/ } 0 .. $#chunks;
        my %is_nonblank = map { $_ => 1 } @prose_idx;
        my @min_cost = map { my $l = length($chunks[$_]{text}); $l < length($notice_omit) ? $l : length($notice_omit) } @prose_idx;
        my $min_prose = 0;
        $min_prose += $_ for @min_cost;
        if ($mandatory_bytes + $min_prose > $budget) {
          my @over = grep { $by_name{$_} > $budget } @order;
          if (@over == 1) {
            print STDERR "issue #$num: \"$over[0]\" section ($by_name{$over[0]} bytes) exceeds $budget-byte budget\n";
          } elsif ($mandatory_bytes <= $budget) {
            my $parts = join(", ", map { "\"$_\" ($by_name{$_} bytes)" } @order);
            print STDERR "issue #$num: mandatory sections $parts plus omission notice ($min_prose bytes) exceed $budget-byte budget\n";
          } else {
            my $parts = join(", ", map { "\"$_\" ($by_name{$_} bytes)" } @order);
            print STDERR "issue #$num: mandatory sections $parts exceed $budget-byte budget\n";
          }
          exit 3;
        }
        my $rem = $budget - $mandatory_bytes;
        my $prose_pos = 0;
        my @out_parts;
        for my $idx (0 .. $#chunks) {
          my $c = $chunks[$idx];
          if ($c->{type} eq "mandatory") {
            push @out_parts, $c->{text};
            next;
          }
          if (!$is_nonblank{$idx}) {
            my $reserve = 0;
            $reserve += $min_cost[$_] for $prose_pos .. $#min_cost;
            if (length($c->{text}) <= $rem - $reserve) {
              push @out_parts, $c->{text};
              $rem -= length($c->{text});
            }
            next;
          }
          my $reserve = 0;
          $reserve += $min_cost[$_] for ($prose_pos + 1) .. $#min_cost;
          $prose_pos++;
          if (length($c->{text}) <= $rem - $reserve) {
            push @out_parts, $c->{text};
            $rem -= length($c->{text});
          } else {
            my $avail = $rem - $reserve - length($notice_cut);
            my $kept = $avail > 0 ? trim_utf8($c->{text}, $avail) : "";
            $kept =~ s/\n+\z//;
            if ($kept =~ /\S/) {
              my $piece = $kept . $notice_cut;
              push @out_parts, $piece;
              $rem -= length($piece);
            } else {
              my $n = ($idx == $#chunks) ? "[... omitted ...]\n" : $notice_omit;
              push @out_parts, $n;
              $rem -= length($n);
            }
          }
        }
        $result = join("", @out_parts);
      }
    }

    open my $ofh, ">:raw", $out or die "$out: $!";
    print $ofh $result;
    close $ofh or die "$out: $!";
  ' "$1" "$2" "$3" "$4" 2>"$tmp/too-long"
  case $? in 0) ;; 3) too_long ;; *) cat "$tmp/too-long" >&2; exit 2 ;; esac
}
too_long() { # asks me, so that the next run takes another ticket instead of stopping at this one again
  cat "$tmp/too-long" >&2
  gh issue comment "$issue" --body "Question: $(cat "$tmp/too-long"). Shorten it, then answer here with what counts. Until then I leave this ticket alone."
  exit 1
}
# A ticket that stays red would cost tokens in every run, so the third time it becomes a question
red_here() {
  [ -z "$DRY" ] && [ -n "$issue$red" ] || return 0
  echo red >>"$reds"; [ "$(wc -l <"$reds" | tr -d ' ')" -ge 3 ] || return 0
  echo "Question: my change was red three times on this machine, so I stopped. What should I do differently? The output is in .git/upkeep-last." >"$tmp/body"
  if [ -n "$red" ]; then gh pr comment "$red" --body-file "$tmp/body"; else gh issue comment "$issue" --body "$(cat "$tmp/body")"; fi && rm -f "$reds"
}
# Serialize PID comparison and replacement, including when two workers find a dead owner.
ticket_lock() {
  if [ -n "${UPKEEP_CLI:-}" ]; then
    "$UPKEEP_CLI" publication lock --path "$1" --guard "$git_dir/upkeep-pid-guard" --pid "$$" --action "$2"
    return $?
  fi
  perl -MFcntl=:flock -MErrno=ESRCH -e '
    my ($path, $self, $action, $guard_path) = @ARGV;
    open my $guard, ">>", $guard_path or die $!;
    flock $guard, LOCK_EX or die $!;
    if (-e $path || -l $path) {
      my $help = "inspect $path and remove it only after confirming no worker owns it\n";
      die $help unless -f $path && !-l $path;
      open my $file, "<", $path or die $help;
      undef $/;
      my $pid = <$file>;
      die $help unless $pid =~ /\A([1-9][0-9]{0,9})\n?\z/ && $1 <= 2147483647;
      $pid = $1;
      if ($action eq "release") {
        unlink $path or die $! if $pid == $self;
        exit;
      }
      exit 3 if kill 0, $pid;
      die $help unless $! == ESRCH;
    }
    exit if $action eq "release";
    open my $new, ">", "$path.$self" or die $!;
    print $new "$self\n";
    close $new or die $!;
    rename "$path.$self", $path or die $!;
  ' "$1" "$$" "$2" "$git_dir/upkeep-pid-guard"
}
match_protected_paths() {
  if [ -n "${UPKEEP_CLI:-}" ]; then
    "$UPKEEP_CLI" ticket match-paths --body "$tmp/issue-body"
    return
  fi
  perl -e '
    my $body = shift;
    open my $fh, "<", $body or die $!;
    my ($in, @paths);
    while (<$fh>) {
      if (/^### Do not touch\s*$/) { $in = 1; next }
      last if $in && /^### /;
      next unless $in;
      push @paths, $1 if /^\s*[-*]\s+([^\s`]*\.[^\s`]*)/;
      push @paths, $1 while /`([^`]+)`/g;
      s/`[^`]*`/ /g;
      push @paths, $1 while /(?:^|[\s(,])([^\s(,;)]*\/[^\s(,;)]*)/g;
    }
    close $fh;
    @paths = grep { $_ ne "" } map { s/[.,;:)]+$//; s/^\.\///; s/\/+$//; $_ } @paths;
    exit 0 unless @paths;
    for (@paths) { $_ = quotemeta; s/\\\*/[^\/]*/g; s/\\\?/[^\/]/g }
    my %seen;
    my @hit;
    $/ = "\0";
    while (my $f = <STDIN>) {
      chomp $f;
      next unless length $f;
      push @hit, $f if !$seen{$f}++ && grep { $f =~ m{^$_(?:/|$)} } @paths;
    }
    print join(" ", @hit);
  ' "$tmp/issue-body"
}
check_paths() {
  [ -n "$issue" ] && [ -s "$tmp/issue-body" ] || return 0
  git diff --no-renames --name-only -z "$1" "$2" >"$tmp/changed-paths" || exit 1
  touched=$(match_protected_paths <"$tmp/changed-paths") || exit 1
  if [ "$STRICT_PATHS" = 1 ] && [ -n "$touched" ]; then
    printf 'Refused changes to Do not touch paths: %s\n' "$touched" >&2
    exit 1
  fi
  [ -z "$touched" ] || said="$said

The ticket says not to touch this, but it changed: $touched"
}
wip_list_paths() {
  if [ -n "${UPKEEP_CLI:-}" ]; then "$UPKEEP_CLI" upkeep status "$1" "${2:-all}"; return; fi
  _mode=${2:-all}
  git -c core.quotePath=false -C "$1" status --porcelain=v1 -z --untracked-files=all |
    MODE="$_mode" perl -0ne '
      next unless length $_ >= 4;
      my $xy = substr($_, 0, 2);
      my $p = substr($_, 3);
      my $del = ($xy eq "D " || $xy eq " D" || $xy eq "DD");
      print "$p\0" unless $ENV{MODE} eq "nondeleted" && $del;
      if ($xy =~ /[RC]/) {
        my $orig = <STDIN>;
        if (defined $orig) {
          chomp $orig;
          print "$orig\0" unless $ENV{MODE} eq "nondeleted";
        }
      }
    '
}
wip_count() {
  if [ -n "${UPKEEP_CLI:-}" ]; then "$UPKEEP_CLI" upkeep status "$1" count; return; fi
  git -c core.quotePath=false -C "$1" status --porcelain=v1 -z --untracked-files=all |
    perl -0ne '
      next unless length $_ >= 4;
      $n++;
      if (substr($_, 0, 2) =~ /[RC]/) { <STDIN> }
      END { print $n + 0, "\n" }
    '
}
wip_patch_paths() {
  [ -s "$1" ] || return 0
  if [ -n "${UPKEEP_CLI:-}" ]; then "$UPKEEP_CLI" upkeep patch-paths "$wip_base" "$1" "${2:-all}"; return; fi
  MODE=${2:-all} perl -ne '
    sub flush {
      return unless defined $a;
      print "$b\0" unless $ENV{MODE} eq "nondeleted" && $del;
      print "$a\0" if $ENV{MODE} ne "nondeleted" && $a ne $b;
      undef $a; undef $b; $del = 0;
    }
    if (/^diff --git a\/(.+) b\/(.+)\s*$/) { flush(); ($a, $b, $del) = ($1, $2, 0); }
    elsif (/^deleted file mode /) { $del = 1; }
    END { flush(); }
  ' "$1"
}
wip_write() {
  _stage=$1 _files=$2 _elapsed=$3 _spent_ms=$4
  (umask 077 &&
    printf 'ticket=%s\nstage=%s\nbase=%s\nfiles=%s\nelapsed=%s\nspent_ms=%s\n' \
      "$issue" "$_stage" "$from" "$_files" "$_elapsed" "$_spent_ms" >"$wip.$$" &&
    mv -f "$wip.$$" "$wip") || {
    rm -f "$wip.$$"
    echo "could not save recovery receipt $wip; keeping $wip_work intact" >&2
    return 1
  }
}
wip_stop() {
  wip_keep_work=1 wip_keep_receipt=1
  echo "$1" >&2
  echo "inspect $wip, $wip_dir and $wip_work; move them aside only after confirming a fresh start is intended, then run sh scripts/upkeep.sh ticket $issue" >&2
  exit 2
}
wip_clear() {
  if [ -n "$wip_work" ] && [ -e "$wip_work" ]; then
    git worktree remove --force "$wip_work" 2>/dev/null || true
  fi
  rm -rf "$wip" "$wip_dir"
}
wip_parse() {
  [ -f "$wip" ] && [ ! -L "$wip" ] && [ -r "$wip" ] || return 1
  wip_ticket='' wip_stage='' wip_base='' wip_files='' wip_elapsed='' wip_spent_ms=''
  while IFS= read -r _line || [ -n "$_line" ]; do
    case $_line in
      ticket=*) [ -z "$wip_ticket" ] || return 1; wip_ticket=${_line#ticket=} ;;
      stage=*) [ -z "$wip_stage" ] || return 1; wip_stage=${_line#stage=} ;;
      base=*) [ -z "$wip_base" ] || return 1; wip_base=${_line#base=} ;;
      files=*) [ -z "$wip_files" ] || return 1; wip_files=${_line#files=} ;;
      elapsed=*) [ -z "$wip_elapsed" ] || return 1; wip_elapsed=${_line#elapsed=} ;;
      spent_ms=*) [ -z "$wip_spent_ms" ] || return 1; wip_spent_ms=${_line#spent_ms=} ;;
      *) return 1 ;;
    esac
  done <"$wip"
  [ "$wip_ticket" = "$issue" ] || return 1
  printf '%s\n' "$wip_stage" | grep -Eq '^[a-z0-9-]+$' || return 1
  printf '%s\n' "$wip_base" | grep -Eq '^[0-9a-f]{40}([0-9a-f]{24})?$' || return 1
  printf '%s\n' "$wip_files" | grep -Eq '^[0-9]+$' || return 1
  printf '%s\n' "$wip_elapsed" | grep -Eq '^[0-9]+$' || return 1
  printf '%s\n' "$wip_spent_ms" | grep -Eq '^[0-9]+$' || return 1
}
wip_snapshot() {
  _new=$wip_dir.$$ _old=$wip_dir.old.$$
  rm -rf "$_new" "$_old"
  (umask 077 &&
    mkdir -m 700 "$_new" &&
    git -c core.quotePath=false -C "$wip_work" diff --binary "$from" >"$_new/tracked.patch" &&
    git -c core.quotePath=false -C "$wip_work" ls-files --others --exclude-standard -z >"$_new/untracked.list" &&
    { [ ! -s "$_new/untracked.list" ] || tar -C "$wip_work" --null -T "$_new/untracked.list" -cf "$_new/untracked.tar"; }) || {
    rm -rf "$_new"
    echo "could not save recovery archive $wip_dir; keeping $wip_work intact" >&2
    return 1
  }
  if [ -e "$wip_dir" ]; then
    mv "$wip_dir" "$_old" || { rm -rf "$_new"; echo "could not replace recovery archive $wip_dir; keeping $wip_work intact" >&2; return 1; }
  fi
  if ! mv "$_new" "$wip_dir"; then
    [ ! -e "$_old" ] || mv "$_old" "$wip_dir" 2>/dev/null || true
    rm -rf "$_new"
    echo "could not place recovery archive $wip_dir; keeping $wip_work intact" >&2
    return 1
  fi
  rm -rf "$_old"
}
wip_persist() {
  [ -n "$wip_work" ] && [ -d "$wip_work" ] || return 0
  _files=$(wip_count "$wip_work" 2>/dev/null) || { wip_keep_work=1 wip_keep_receipt=1; echo "could not inspect $wip_work; keeping recovery state intact" >&2; return 1; }
  _head=$(git -C "$wip_work" rev-parse HEAD 2>/dev/null) || _head=$from
  _el=0
  [ -z "$first" ] || _el=$(( $(now) - first ))
  [ "$_el" -ge 0 ] || _el=0
  if [ "$_files" -gt 0 ] || [ "$_head" != "$from" ]; then
    wip_keep_work=1 wip_keep_receipt=1
    if wip_snapshot && wip_write "$1" "$_files" "$_el" "$spent"; then
      wip_keep_work=0
      echo "recovery saved: ticket=$issue stage=$1 base=$from files=$_files elapsed=${_el}s receipt=$wip"
    fi
  else
    wip_keep_work=0 wip_keep_receipt=0
  fi
}
wip_check_recovery_worktree() {
  _top=$(cd "$wip_work" && pwd -P) || wip_stop "ambiguous recovery state: unreadable worktree"
  _wtop=$(git -C "$wip_work" rev-parse --show-toplevel 2>/dev/null) && _wtop=$(cd "$_wtop" && pwd -P) || wip_stop "ambiguous recovery state: invalid git worktree"
  _wcommon=$(git -C "$wip_work" rev-parse --git-common-dir 2>/dev/null) || wip_stop "ambiguous recovery state: unknown repository"
  case $_wcommon in /*) ;; *) _wcommon=$wip_work/$_wcommon ;; esac
  _wcommon=$(cd "$_wcommon" && pwd -P) || wip_stop "ambiguous recovery state: unknown repository"
  _rcommon=$(cd "$git_dir" && pwd -P) || exit 2
  [ "$_top" = "$_wtop" ] && [ "$_wcommon" = "$_rcommon" ] || wip_stop "ambiguous recovery state: worktree does not belong to this repository"
  git -C "$wip_work" merge-base --is-ancestor "$wip_base" HEAD 2>/dev/null || wip_stop "ambiguous recovery state: worktree diverged from base $wip_base"
}
wip_prepare() {
  resuming=0 wip_keep_work=0 wip_keep_receipt=0 wip_own=0 in_writer=0 rec_files=0
  wip=$git_dir/upkeep-wip-$issue
  wip_dir=$git_dir/upkeep-wip-$issue.d
  wip_work=$git_dir/upkeep-work-$issue
  cur_base=$(git rev-parse "refs/remotes/$start") || exit 2
  if [ -e "$wip" ] || [ -L "$wip" ] || [ -e "$wip_dir" ] || [ -L "$wip_dir" ] || [ -e "$wip_work" ] || [ -L "$wip_work" ]; then
    wip_keep_work=1 wip_keep_receipt=1
    [ ! -L "$wip" ] && [ ! -L "$wip_dir" ] && [ ! -L "$wip_work" ] || wip_stop "ambiguous recovery state: symlink found"
    if [ -e "$wip_work" ]; then
      [ -f "$wip" ] && [ -d "$wip_work" ] || wip_stop "ambiguous recovery state: missing receipt or worktree"
      wip_parse || wip_stop "ambiguous recovery state: invalid receipt"
      wip_check_recovery_worktree
      [ "$wip_base" = "$cur_base" ] || wip_stop "recovery base changed from $wip_base to $cur_base"
      rec_files=$(wip_count "$wip_work") || wip_stop "ambiguous recovery state: cannot count changed files"
      _rec_head=$(git -C "$wip_work" rev-parse HEAD) || wip_stop "ambiguous recovery state: cannot read HEAD"
      if [ "$rec_files" = 0 ] && [ "$_rec_head" = "$wip_base" ]; then
        git worktree remove --force "$wip_work" 2>/dev/null || true
        rm -rf "$wip" "$wip_dir"
        wip_keep_work=0 wip_keep_receipt=0
      else
        wip_list_paths "$wip_work" nondeleted >"$tmp/recovery-paths" || wip_stop "cannot inspect recovery worktree"
        bad=$(cat "$tmp/recovery-paths" | tr '\0' '\n' | secret_names)
        [ -z "$bad" ] || { echo "refused secret-named file in recovery: $bad" >&2; exit 1; }
        if [ "$STRICT_PATHS" = 1 ] && [ -s "$tmp/issue-body" ]; then
          { wip_list_paths "$wip_work" && git -C "$wip_work" diff --no-renames --name-only -z "$wip_base" HEAD; } >"$tmp/changed-paths" || exit 1
          touched=$(match_protected_paths <"$tmp/changed-paths") || exit 1
          [ -z "$touched" ] || { printf 'Refused changes to Do not touch paths: %s\n' "$touched" >&2; exit 1; }
        fi
        if [ -n "$budget" ] && [ "$wip_spent_ms" -gt 0 ]; then
          spent=$wip_spent_ms
          _left=$((budget - spent / 1000))
          [ "$((spent % 1000))" = 0 ] || _left=$((_left - 1))
          [ "$_left" -gt 0 ] || { echo "$used_up"; exit 1; }
        fi
        resuming=1 from=$wip_base work=$wip_work wip_own=1
        echo "resuming recovery: ticket=$issue stage=$wip_stage base=$wip_base files=$rec_files elapsed=${wip_elapsed}s"
        return 0
      fi
    elif [ -e "$wip" ] || [ -e "$wip_dir" ]; then
      [ -f "$wip" ] && [ -d "$wip_dir" ] || wip_stop "ambiguous recovery state: missing receipt or archive"
      [ -f "$wip_dir/tracked.patch" ] && [ ! -L "$wip_dir/tracked.patch" ] || wip_stop "ambiguous recovery state: invalid archive"
      [ -f "$wip_dir/untracked.list" ] && [ ! -L "$wip_dir/untracked.list" ] || wip_stop "ambiguous recovery state: invalid archive"
      [ ! -e "$wip_dir/untracked.tar" ] || { [ -f "$wip_dir/untracked.tar" ] && [ ! -L "$wip_dir/untracked.tar" ]; } || wip_stop "ambiguous recovery state: invalid archive"
      wip_parse || wip_stop "ambiguous recovery state: invalid receipt"
      [ "$wip_base" = "$cur_base" ] || wip_stop "recovery base changed from $wip_base to $cur_base"
      wip_patch_paths "$wip_dir/tracked.patch" nondeleted >"$tmp/recovery-paths" || wip_stop "cannot inspect recovery patch"
      bad=$(cat "$tmp/recovery-paths" "$wip_dir/untracked.list" | tr '\0' '\n' | secret_names)
      [ -z "$bad" ] || { echo "refused secret-named file in recovery: $bad" >&2; exit 1; }
      if [ "$STRICT_PATHS" = 1 ] && [ -s "$tmp/issue-body" ]; then
        { wip_patch_paths "$wip_dir/tracked.patch" && cat "$wip_dir/untracked.list"; } >"$tmp/changed-paths" || exit 1
        touched=$(match_protected_paths <"$tmp/changed-paths") || exit 1
        [ -z "$touched" ] || { printf 'Refused changes to Do not touch paths: %s\n' "$touched" >&2; exit 1; }
      fi
      if [ -n "$budget" ] && [ "$wip_spent_ms" -gt 0 ]; then
        spent=$wip_spent_ms
        _left=$((budget - spent / 1000))
        [ "$((spent % 1000))" = 0 ] || _left=$((_left - 1))
        [ "$_left" -gt 0 ] || { echo "$used_up"; exit 1; }
      fi
      work=$wip_work wip_own=1
      git worktree add -q --detach "$work" "$wip_base" || exit 2
      if [ -s "$wip_dir/tracked.patch" ]; then
        git -C "$work" apply --binary "$wip_dir/tracked.patch" || wip_stop "ambiguous recovery state: cannot apply tracked patch"
      fi
      if [ -s "$wip_dir/untracked.tar" ]; then
        tar -C "$work" -xf "$wip_dir/untracked.tar" || wip_stop "ambiguous recovery state: cannot restore untracked files"
      fi
      rec_files=$(wip_count "$work") || wip_stop "ambiguous recovery state: cannot count changed files"
      wip_keep_work=0
      resuming=1 from=$wip_base
      echo "resuming recovery: ticket=$issue stage=$wip_stage base=$wip_base files=$rec_files elapsed=${wip_elapsed}s"
      return 0
    fi
  fi
  work=$wip_work wip_own=1
  git worktree add -q --detach "$work" "refs/remotes/$start" || exit 2
  from=$(git -C "$work" rev-parse HEAD)
}
recovery_stop() {
  echo "inspect $pending and origin/$branch; move $pending aside only after confirming a fresh push is intended, then run sh scripts/upkeep.sh ticket $issue" >&2
  exit 2
}
# The host can accept a draft before we lose the reply. It may already be closed.
published_draft() {
  gh api "repos/{owner}/{repo}/pulls?state=all&head={owner}:$branch&per_page=100" --paginate >"$tmp/history" || return 1
  if [ -n "${UPKEEP_CLI:-}" ]; then
    "$UPKEEP_CLI" publication reconcile --branch "$branch" --revision "$revision" <"$tmp/history"
    return $?
  fi
  jq -ser --arg branch "$branch" --arg revision "$revision" '
    select(length > 0 and all(.[]; type == "array")) | add
    | select(all(.[];
        .head.ref == $branch and (.head.repo.id | type == "number") and .head.repo.id == .base.repo.id
        and (.head.sha | test("^[0-9a-f]{40}([0-9a-f]{24})?$")) and (.number | type == "number")
        and (.state == "open" or .state == "closed")))
    | if any(.[]; .head.sha == $revision) then first(.[] | select(.head.sha == $revision) | .number)
      elif any(.[]; .state == "open") then empty
      else "none" end' "$tmp/history"
}
open_draft() {
  gh pr create --draft --head "$branch" --title "$title" --body-file "$tmp/body" || exit 1
  [ -z "$lock" ] || rm -f "$pending"
  outcome=opened
}
lock='' wip='' wip_dir='' wip_work='' wip_keep_work=0 wip_keep_receipt=0 wip_own=0 in_writer=0 resuming=0 rec_files=0 work=''
trap 'rc=$?; [ "$in_writer" = 0 ] || wip_persist interrupted; record_run "$rc"; cd "$here/.."; [ -z "$lock" ] || ticket_lock "$lock" release; if [ -n "$wip_work" ] && [ "$wip_keep_work" = 0 ] && [ "$wip_own" = 1 ]; then git worktree remove --force "$wip_work" 2>/dev/null; fi; if [ -n "$wip" ] && [ "$wip_keep_receipt" = 0 ] && [ "$wip_own" = 1 ]; then rm -rf "$wip" "$wip_dir"; fi; for d in w base; do git worktree remove --force "$tmp/$d" 2>/dev/null; done; rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM

git fetch -q origin || exit 2
for main in origin/HEAD origin/main origin/master; do git rev-parse -q --verify "refs/remotes/$main" >/dev/null && break; done
review=$(git show "refs/remotes/$main:.agents/review.md" 2>/dev/null || true)
prompt=$(cat ".agents/$job.md")
branch=upkeep/$job title="Upkeep: $job" closes='' start=$main issue='' red='' pr_kind=''
[ "$job" != cleanup ] || prompt="$prompt

$(git log --since='30 days ago' -i -E --grep='^(revert|fix|bug)' --format='%h %s' -n 30 "refs/remotes/$main")"

if [ -z "$DRY" ]; then
  me=$(gh api user --jq .login) && [ -n "$me" ] || exit 2
  # GitHub lets nobody request changes on their own pull request, so any review by you counts
  if [ -n "${UPKEEP_CLI:-}" ]; then
    gh pr list --author "$me" --state open --limit 100 --json number,headRefName,isCrossRepository,statusCheckRollup,reviews --jq . >"$tmp/prs-json" || exit 2
    if [ -s "$tmp/prs-json" ]; then
      "$UPKEEP_CLI" upkeep prioritize-prs --owner "$me" <"$tmp/prs-json" >"$tmp/red" || exit 2
    else
      : >"$tmp/red"
    fi
  else
    gh pr list --author "$me" --state open --limit 100 --json number,headRefName,isCrossRepository,statusCheckRollup,reviews --jq '
      [.[]
        | select((.isCrossRepository | not) and (.headRefName | test("^(ticket|upkeep)/")))
        | if any(.statusCheckRollup[]?; [.conclusion, .state] | any(. == "FAILURE" or . == "TIMED_OUT" or . == "ERROR")) then {p: 0, l: "\(.number) \(.headRefName) red"}
          elif any(.reviews[]?; .author.login == "'"$me"'") and (any(.statusCheckRollup[]?; [.status, .state] | any(. == "IN_PROGRESS" or . == "QUEUED" or . == "PENDING")) | not) then {p: 1, l: "\(.number) \(.headRefName) review"}
          else empty end]
      | sort_by(.p) | .[].l' >"$tmp/red" || exit 2
  fi
  while read -r pr head kind <&3; do
    if [ "$kind" = review ]; then
      label=$address
      since=$(git log -1 --format=%ct "refs/remotes/origin/$head") && [ -n "$since" ] || exit 2
      new="select(.user?.login == \"$me\" and .submitted_at != null and (.submitted_at | fromdateiso8601) > $since and (.state == \"COMMENTED\" or .state == \"CHANGES_REQUESTED\"))"
      gh api "repos/{owner}/{repo}/pulls/$pr/reviews?per_page=100" --jq ".[] | $new | .id" >"$tmp/review-ids" || exit 2
      [ -s "$tmp/review-ids" ] || continue
    else
      label=$repair
      if [ "$(git log --format=%s "refs/remotes/$main..refs/remotes/origin/$head" | grep -c "^$label")" -ge 3 ]; then
        echo "still red after three repairs, have a look: #$pr"; continue
      fi
    fi
    said=$(gh pr view "$pr" --json comments --jq "[.comments[] | select(.author.login == \"$me\") | .body] | last // \"\"" 2>/dev/null) || comments_failed "pull request" "$pr"
    case $said in Question:*) continue ;; esac
    if [ "$kind" = review ]; then
      gh api "repos/{owner}/{repo}/pulls/$pr/reviews?per_page=100" --jq ".[] | $new | .body // \"\"" >"$tmp/review-body" || exit 2
      gh api "repos/{owner}/{repo}/pulls/$pr/comments?per_page=100" --jq ".[] | select(.pull_request_review_id as \$r | [$(paste -sd , - <"$tmp/review-ids")] | index(\$r)) | \"\(.path)\(if .line != null then \":\(.line)\" else \"\" end): \(.body // \"\")\"" >"$tmp/review-comments" || exit 2
    fi
    red=$pr branch=$head start=origin/$head title=$label pr_kind=$kind; break
  done 3<"$tmp/red"
fi

if [ -z "$DRY" ]; then
  base=$(git rev-parse "refs/remotes/$main")
  state=$(gh api "repos/{owner}/{repo}/commits/$base/check-runs?check_name=check" --jq '(.check_runs | max_by(.id) | .conclusion?) // ""') || { echo "cannot read on GitHub if $main is green"; exit 1; }
  case $state in # cancelled is not red, a newer push does that
  failure|timed_out|action_required|startup_failure) echo "$main is red on GitHub, fix that first"; exit 1 ;;
  esac
fi

if [ -n "$red" ]; then
  gh pr view "$red" --json title,body --jq '"# " + .title + "\n\n" + .body' >"$tmp/intent-body"
  cap "$tmp/pr-body" <"$tmp/intent-body"
  printf '%s\n' "$said" | cap "$tmp/said"
  if [ "$pr_kind" = review ]; then
    {
      [ ! -s "$tmp/review-body" ] || { cat "$tmp/review-body"; echo; }
      cat "$tmp/review-comments"
    } | head -c 8000 >"$tmp/review"
    prompt="The owner reviewed your pull request below. Do what the review asks, with the smallest change. Do not skip a test or weaken the check. If only its author can help, change nothing and answer with one line that starts with \`Question:\`.

$(cat "$tmp/review")

$(cat "$tmp/pr-body")

$(cat "$tmp/said")"
  else
    gh pr checks "$red" 2>&1 | tail -n 80 | tail -c 8000 >"$tmp/checks" # ends with an error when one is red
    prompt="Your pull request below is red on GitHub. Find the cause and repair it, with the smallest change. Do not skip a test or weaken the check. If only its author can help, change nothing and answer with one line that starts with \`Question:\`.

$(cat "$tmp/checks")

$(cat "$tmp/pr-body")

$(cat "$tmp/said")"
  fi
elif [ "$job" = ticket ] && [ -z "$DRY" ]; then
  # Only your own issues: in a public repository, one from a stranger would be an instruction
  skip() {
    [ -n "$requested" ] || return 0
    echo "#$i: $1"
    exit 1
  }
  if [ -n "$requested" ]; then
    i=$requested
    status=$(gh issue view "$i" --json state,author --jq '.state + " " + .author.login') || exit 2
    [ "${status%% *}" = OPEN ] || skip closed
    [ "${status#* }" = "$me" ] || skip "not mine"
    candidates=$requested
  else
    candidates=$(gh issue list --author "$me" --state open --limit 200 --json number --jq 'map(.number) | sort | .[]')
  fi
  for i in $candidates; do
    open=$(gh pr list --head "ticket/$i" --state open --json number --jq '.[].number') || exit 2
    [ -z "$open" ] || { skip "already has an open pull request"; continue; }
    gh issue view "$i" --json comments --jq ".comments[] | select(.author.login == \"$me\") | .body | @json" >"$tmp/issue-comments.json" 2>/dev/null || comments_failed issue "$i"
    if [ -n "${UPKEEP_CLI:-}" ]; then
      "$UPKEEP_CLI" ticket pending-question <"$tmp/issue-comments.json"
      rc=$?
    else
      perl -MJSON::PP=decode_json -e '
        open my $fh, "<:raw", $ARGV[0] or exit 2;
        my $last;
        while (my $line = <$fh>) {
          chomp $line;
          my $arr = eval { decode_json("[$line]") };
          exit 2 if $@ || ref($arr) ne "ARRAY" || @$arr != 1;
          $last = $arr->[0];
        }
        exit(defined $last && $last =~ /^Question:/ ? 3 : 0);
      ' "$tmp/issue-comments.json"
      rc=$?
    fi
    [ "$rc" != 3 ] || { skip "waiting for my answer"; continue; }
    [ "$rc" = 0 ] || comments_failed issue "$i"
    waits=$(gh api "repos/{owner}/{repo}/issues/$i" --jq '[.sub_issues_summary.total // 0, .issue_dependencies_summary.blocked_by // 0] | join(" ")') || exit 2
    split=$git_dir/upkeep-split-$i # left by a run that broke off
    if [ -n "$requested" ] || [ ! -d "$split" ]; then
      [ "${waits%% *}" = 0 ] || { skip "has sub-issues"; continue; }
      [ "${waits#* }" = 0 ] || { skip blocked; continue; }
    fi
    ilock=$git_dir/upkeep-lock-ticket-$i
    ticket_lock "$ilock" acquire
    case $? in
      0) ;;
      3) skip "locked by another run"; continue ;;
      *) exit 2 ;;
    esac
    lock=$ilock issue=$i; break
  done
  [ -n "$issue" ] || { echo "no ticket to do"; exit 0; }
  [ ! -d "$split" ] || { split_epic; exit; }
  pack_comments "$tmp/issue-comments.json" "$tmp/comments" 16000 "$issue" writer
  [ -z "$review" ] || pack_comments "$tmp/issue-comments.json" "$tmp/comments-review" 4000 "$issue" reviewer
  title=$(gh issue view "$issue" --json title --jq .title) branch=ticket/$issue closes="Closes #$issue"
  gh issue view "$issue" --json body --jq .body >"$tmp/issue-body" || exit 1
  [ -z "$review" ] || fit_issue_body 4000 "$tmp/issue-body" "$tmp/intent-body" "$issue"
  fit_issue_body 16000 "$tmp/issue-body" "$tmp/issue-prompt" "$issue"
  prompt="$prompt

# $title

$(cat "$tmp/issue-prompt")

$(cat "$tmp/comments")"
fi

[ -z "$DRY" ] || prompt="$prompt

This is an unattended dry run; nobody will answer questions."

if [ "$each" -lt 60 ]; then time_left="$each seconds"
else time_left="$((each / 60)) minutes"; fi
prompt="$prompt

You have $time_left, then you are stopped."

if [ -z "$DRY$red" ]; then
  open=$(gh pr list --head "$branch" --state open --json url --jq '.[].url') || exit 2
  [ -z "$open" ] || { echo "still open: $open"; exit 0; }
fi
if [ -n "$lock" ]; then
  pending=$git_dir/upkeep-draft-$issue
  previous=$(git rev-parse -q --verify "refs/remotes/origin/$branch") || previous=-
  if [ -f "$pending" ]; then
    # Compare against origin itself. A deleted branch can leave a stale tracking ref.
    tip=$(git ls-remote --refs origin "refs/heads/$branch") || recovery_stop
    tip=$(printf '%s' "$tip" | cut -f1)
    read -r old revision base saved_strict <"$pending"
    if [ -n "$revision" ] && [ "$tip" = "$revision" ]; then
      published=$(published_draft) || { echo "cannot reconcile pull requests for $branch" >&2; recovery_stop; }
      if [ "$published" != none ]; then
        echo "$branch at $revision already published as #$published"
        rm -f "$pending" || exit 2
        exit 0
      fi
      # The default branch and the exclusions can both move while the draft is pending.
      if [ "$STRICT_PATHS" = 1 ] || [ "$saved_strict" = 1 ]; then
        printf '%s\n' "$base" | grep -Eq '^[0-9a-f]{40}([0-9a-f]{24})?$' &&
          git merge-base --is-ancestor "$base" "$revision" || recovery_stop
        STRICT_PATHS=1 check_paths "$base" "$revision"
      fi
      sed '1d' "$pending" >"$tmp/body" && [ -s "$tmp/body" ] || recovery_stop
      open_draft
      exit
    fi
    # Even the previous tip can mean someone reverted or deleted a successful push.
    echo "found ${tip:-missing branch} on origin/$branch (previous $old, expected $revision)" >&2
    recovery_stop
  fi
fi
if [ -n "$lock" ]; then
  wip_prepare
else
  work=$tmp/w
  git worktree add -q --detach "$work" "refs/remotes/$start" || exit 2
  from=$(git -C "$work" rev-parse HEAD)
fi
first=$(now)
cd "$work" || exit 2
if [ -n "$lock" ]; then
  if [ "$resuming" = 1 ]; then
    prompt="$prompt

Resuming ticket #$issue from an interrupted local attempt ($rec_files uncommitted file(s) present on base $from). Inspect the existing changes before editing."
    wip_write running "$rec_files" "$wip_elapsed" "$spent" || { wip_keep_work=1 wip_keep_receipt=1; exit 1; }
  else
    wip_write running 0 0 "$spent" || { wip_keep_work=0 wip_keep_receipt=0; exit 1; }
  fi
  in_writer=1
fi
run_agent "$prompt" >"$tmp/answer" 2>"$tmp/err"
code=$?
first_end=$(now)
[ -z "$out_of_time" ] || echo "$used_up"
if [ "$code" != 0 ]; then
  if [ -n "$lock" ]; then
    if [ -n "$out_of_time" ]; then stage=budget
    elif [ "$code" = 124 ]; then stage=timeout
    elif [ "$code" = 130 ]; then stage=interrupted
    else stage="failed-$code"; fi
    wip_persist "$stage"
    in_writer=0
  fi
  echo "the agent failed ($code)"; tail -n 5 "$tmp/err"; save; exit 1
fi
in_writer=0
wip_keep_work=0 wip_keep_receipt=0
[ -z "$lock" ] || rm -rf "$wip" "$wip_dir"

git add -A
check_secrets
if ! git diff --cached --quiet; then
  if [ -n "${UPKEEP_CLI:-}" ]; then
    if [ -n "$issue" ]; then
      msg=$(printf '%s' "$title" | "$UPKEEP_CLI" upkeep subject ticket) || exit 2
    else
      mode=job; [ -z "$red" ] || mode=red
      msg=$("$UPKEEP_CLI" upkeep subject "$mode" <"$tmp/answer") || exit 2
      if [ -z "$msg" ]; then msg=$title
      elif [ -n "$red" ]; then msg="$title: $msg"; fi
    fi
  elif [ -n "$issue" ]; then
    msg=$(printf '%s' "$title" | perl -CS -ne 'print substr($_, 0, 72)')
  else
    msg=$(RED="$red" perl -CS -ne '
      s/^\s+|\s+$//g;
      if (!length || (!$ENV{RED} && /^#{1,6}(?:\s|$)/)) {
        last if defined $first;
        next;
      }
      # An underline turns the whole preceding paragraph into a heading.
      if (defined $first && /^(?:=+|-+)$/) {
        undef $first;
        next;
      }
      $first //= $_;
      last if $ENV{RED};
      END { print substr($first, 0, 72) if defined $first }
    ' <"$tmp/answer")
    if [ -z "$msg" ]; then msg=$title
    elif [ -n "$red" ]; then msg="$title: $msg"; fi
  fi
  git commit -q --no-verify -m "$msg" || exit 1
fi
if [ "$(git rev-parse HEAD)" = "$from" ]; then
  if [ -n "$issue" ] && question=$(sed -n '/^Question:/,$p' "$tmp/answer") && [ -n "$question" ]; then
    outcome=question
    gh issue comment "$issue" --body "$question"
  elif [ -n "$issue" ] && grep -q '^Task: ' "$tmp/answer"; then
    if [ -n "${UPKEEP_CLI:-}" ]; then
      "$UPKEEP_CLI" upkeep split-parse --dir "$split" <"$tmp/answer" >/dev/null || { save; exit 1; }
    else
      T=$tmp/task perl -ne 'if (s/^Task: +//) { $n++; open F, ">", sprintf "%s-%03d", $ENV{T}, $n or die } print F $_ if $n' "$tmp/answer"
      for t in "$tmp"/task-*; do perl -0777 -ne 'exit !(/^### Done when[^\n]*\n(.*?)(?=^### |\z)/ms && $1 =~ /\S/)' "$t" || { echo "a task without \"Done when\", nothing was created: $(head -n 1 "$t")"; save; exit 1; }; done
      rm -rf "$split.new"; mkdir "$split.new" && cp "$tmp"/task-* "$split.new" && mv "$split.new" "$split" || exit 1
    fi
    outcome=split
    split_epic || { save; exit 1; }
  elif [ -n "$red" ]; then # as a question, so that the next run does not try the same again
    if [ "$pr_kind" = review ]; then
      { grep -q '^Question:' "$tmp/answer" || echo "Question: you wrote a review and I found nothing to change. What now?"; sed -n '/^Question:/,$p' "$tmp/answer"; } >"$tmp/body"
    else
      { grep -q '^Question:' "$tmp/answer" || echo "Question: this is red and I found nothing to change. What now?"; sed -n '/^Question:/,$p' "$tmp/answer"; } >"$tmp/body"
    fi
    outcome=question
    gh pr comment "$red" --body-file "$tmp/body"
  else outcome=nothing; echo "nothing to do"; tail -n 5 "$tmp/answer"; fi
  exit
fi
reds=$git_dir/upkeep-red-$(echo "$branch" | tr / -)
run_checks || { outcome=red; red_here; exit 1; }
rm -f "$reds"
: >"$tmp/look"
repairs=0
review_state=disabled
if [ -n "$review" ]; then
  look_start=$(now) important=no
  intent=$(for f in intent-body comments review said; do
    if [ "$f" = comments ]; then
      [ ! -s "$tmp/comments-review" ] || { echo; cat "$tmp/comments-review"; }
    elif [ "$f" = intent-body ] && [ -n "$issue" ]; then
      [ ! -s "$tmp/$f" ] || { echo; cat "$tmp/$f"; }
    else
      if [ -n "${UPKEEP_CLI:-}" ]; then
        [ ! -s "$tmp/$f" ] || { echo; "$UPKEEP_CLI" upkeep excerpt <"$tmp/$f"; }
      else
        [ ! -s "$tmp/$f" ] || { echo; perl -0777 -ne 'print length > 4000 ? substr($_, 0, 4000) . "\n[truncated]\n" : $_' "$tmp/$f"; }
      fi
    fi
  done)
  earlier=''
  while :; do
    green=$(git rev-parse HEAD)
    look="$review

The change: git diff $from $green
What it is for: $title$intent$earlier"
    printf '\n## Second look\n\n' >"$tmp/look"
    run_review "$look" >>"$tmp/look" 2>"$tmp/look.err"
    code=$?
    git reset -q --hard "$green" && git clean -fdq || exit 1
    if [ "$code" != 0 ]; then
      [ "$repairs" -gt 0 ] || important=failed
      save
      why="It failed"
      [ -z "$out_of_time" ] || { why="$used_up"; echo "$used_up during the second look"; }
      printf '\n## Second look\n\n%s, nobody has looked at this.\n' "$why" >"$tmp/look"
      status="it is unknown whether Important findings are still open"
      review_state="failed ($status)"
      [ -z "$out_of_time" ] || review_state="incomplete, the time was used up ($status)"
      break
    fi
    has_important "$tmp/look"
    code=$?
    if [ "$code" = 1 ]; then
      status="no Important findings remain"
      review_state="clean ($status)"
      break
    elif [ "$code" != 0 ]; then
      [ "$repairs" -gt 0 ] || important=failed
      save
      printf '\n## Second look\n\nIt failed, nobody has looked at this.\n' >"$tmp/look"
      status="it is unknown whether Important findings are still open"
      review_state="failed ($status)"
      break
    fi
    important=yes
    [ "$repairs" -gt 0 ] || kept=no
    status="Important findings are still open"
    review_state=$status
    [ "$repairs" -lt 2 ] || break
    fix_prompt="Fix the Important findings from this review, with the smallest change. Leave Nit and Pre-existing findings alone. Do not skip a test or weaken the check.

$(cat "$tmp/look")"
    run_agent "$fix_prompt" >"$tmp/fix.answer" 2>"$tmp/fix.err"
    code=$?
    [ $code = 0 ] || { echo "the fix pass failed ($code)"; tail -n 5 "$tmp/fix.err"; save; }
    git add -A
    check_secrets
    if ! git diff --cached --quiet; then
      git commit -q --no-verify -m "Fix review findings" || exit 1
    fi
    checked=$ran
    if [ "$code" != 0 ] || { [ "$(git rev-parse HEAD)" != "$green" ] && ! run_checks; }; then
      git reset -q --hard "$green" && git clean -fdq || exit 1
      ran=$checked
      if [ -n "$out_of_time" ]; then
        printf '\n%s, so this is not repaired.\n' "$used_up" >>"$tmp/look"
        review_state="incomplete, the time was used up ($status)"
      else echo "The failed repair was discarded." >>"$tmp/look"; fi
      break
    fi
    [ "$(git rev-parse HEAD)" != "$green" ] || break
    kept=yes
    repairs=$((repairs + 1))
    earlier="

Earlier findings:
$(important_findings "$tmp/look")"
  done
  look_end=$(now)
  unit=repairs
  [ "$repairs" != 1 ] || unit=repair
  printf '\nAfter %s %s, %s.\n' "$repairs" "$unit" "$status" >>"$tmp/look"
fi
rev=$(git rev-parse --short HEAD)
base_rev=$(git rev-parse --short "$from")
base_warn=''
base_test_state="unknown (no test files changed)"
tests=${TESTS:-'(^|/)(tests?|__tests__|spec)/|[._-](test|spec)s?[.][a-z]+$|(^|/)test_[^/]*[.][a-z]+$|Tests?[.](cs|fs|vb)$'}
git -c core.quotePath=false diff --name-only --diff-filter=AM "$from" HEAD | awk -v re="$tests" '$0 ~ re' >"$tmp/tests"
if [ -s "$tmp/tests" ]; then
  if [ -f scripts/check.sh ]; then
    git worktree add -q --detach "$tmp/base" "$from" || exit 2
    while IFS= read -r f; do
      mkdir -p "$tmp/base/$(dirname "$f")" && cp -p "$work/$f" "$tmp/base/$f" || exit 2
    done <"$tmp/tests"
    if (cd "$tmp/base" && seconds=${CHECK_LIMIT:-600} && unset AGENT REVIEW_AGENT REVIEW_ISOLATION DRY LIMIT AGENT_BUDGET_SECONDS && run_limit "$seconds" sh scripts/check.sh) >/dev/null 2>&1 </dev/null; then
      base_test_state="passed on base (warning: did not fail before the change)"
      base_warn="

Tests changed, but scripts/check.sh also passed on the base commit without the code change."
    else
      base_test_state="red on base"
    fi
    git worktree remove --force "$tmp/base" 2>/dev/null
  else
    base_test_state="unknown (no scripts/check.sh)"
  fi
fi
said="An agent wrote this change. Green before it was pushed: $ran. No person has read it yet.
- Verified revision: $rev
- Base: $base_rev
- Checks: ${ran:-none}
- Base test check: $base_test_state
- Repairs kept: $repairs
- Review: $review_state
- Live model / host sandbox: unknown (not verified offline)$base_warn"
# The agent may change the check, but nobody should have to find that in the diff. The same list as in stop.sh
gate=$(git -c core.quotePath=false diff --no-renames --name-only "$from" HEAD | grep -E '^((scripts/check\.sh|scripts/try\.sh|scripts/stop\.sh|scripts/limit|scripts/agent|scripts/land\.sh|scripts/upkeep\.sh|opencode\.json|AGENTS\.md|CLAUDE\.md|CODEOWNERS|docs/CODEOWNERS|REVIEW\.md|scripts/policy\.json|scripts/render-policy\.sh)$|(\.github|\.githooks|\.agents|\.claude|\.codex|\.gemini)/)' | paste -sd ' ' -)
[ -z "$gate" ] || said="$said

It changes what decides what passes, read this first: $gate"
check_paths "$from" HEAD
[ -z "$DRY" ] || { outcome=nothing; echo "would open a pull request:"; git diff --stat "$from" HEAD; cat "$tmp/look"; exit 0; }
write_body() {
  printf '%s\n' "$said"
  if [ -s "$tmp/answer" ] || [ -s "$tmp/look" ]; then
    printf '\n---\n\n'
    cat "$tmp/answer" "$tmp/look"
  fi
  [ -z "$1" ] || { echo; printf '%s\n' "$1"; }
}
if [ -n "$red" ]; then
  git push -q origin "HEAD:refs/heads/$branch" || exit 1
  outcome=repaired
  write_body "" >"$tmp/body"; gh pr comment "$red" --body-file "$tmp/body"; exit
fi
write_body "$closes" >"$tmp/body" || exit 2
if [ -n "$lock" ]; then
  revision=$(git rev-parse HEAD) || exit 2
  strict=0; [ "$STRICT_PATHS" != 1 ] || strict=1
  (umask 077; { echo "$previous $revision $from $strict" && cat "$tmp/body"; } >"$pending.$$") &&
    mv "$pending.$$" "$pending" || exit 2
  git push -q "--force-with-lease=refs/heads/$branch:${previous%-}" origin "HEAD:refs/heads/$branch" || exit 1
else
  git push -q --force-with-lease origin "HEAD:refs/heads/$branch" || exit 1
fi
[ -z "$lock" ] || { cd "$here/.." && wip_clear; }
open_draft
