#!/bin/sh
# Runs when the agent wants to end its turn. Claude Code, Codex, Gemini CLI and Grok Build all call
# this file and all understand its answer: nothing means go, "block" sends the agent back.
limit=${CHECK_LIMIT:-300} # seconds. The hook's own timeout in the agent's config has to be longer
cd "$(dirname "$0")/.." || exit 1
# Optional clone-local pin, one line each: trusted resolver, store, version, trusted manifest.
pin=$(git rev-parse --git-path agent-cli) || exit 1
if [ -e "$pin" ] || [ -L "$pin" ]; then
  unavailable() {
    echo '{"decision":"block","reason":"Restore the pinned CLI and trusted manifest for agent-cli."}'
    exit 1
  }
  [ -f "$pin" ] && [ ! -L "$pin" ] || unavailable
  { IFS= read -r resolver && IFS= read -r store && IFS= read -r version && IFS= read -r manifest; } <"$pin" || unavailable
  for path in "$resolver" "$store" "$manifest"; do
    case $path in /*) ;; *) unavailable ;; esac
  done
  cli=$("$resolver" dist resolve "$store" "$version" "$manifest") || unavailable
  case $cli in /*) [ -x "$cli" ] || unavailable ;; *) unavailable ;; esac
  exec "$cli" stop
fi
session=$([ -t 0 ] || sed -n 's/.*"session_id" *: *"\([A-Za-z0-9_-]*\)".*/\1/p' | head -n 1)
state=$(git rev-parse --git-path agent-check) && mkdir -p "$state" || exit 1
tries=$state/tries-${session:-none}
say() { # <key> <text>, plus stdin. As JSON, because it is the one form all of them read
  perl -e 'undef $/; my ($k, $t) = @ARGV; my $x = $t . <STDIN>; $x =~ s/[^\x00-\x7f]+/?/g unless utf8::decode(my $y = $x);
    $x =~ s/([\\"])/\\$1/g; $x =~ s/\n/\\n/g; $x =~ s/([\x00-\x1f])/sprintf "\\u%04x", ord $1/ge;
    print $k eq "reason" ? "{\"decision\":\"block\",\"reason\":\"$x\"}\n" : "{\"systemMessage\":\"$x\"}\n"' "$1" "$2"
}
excerpt() { # keeps <= 8000 bytes; if longer, keeps the first failure, a gap marker and the end
  perl -e '
    undef $/; my $raw = <STDIN>; my $max = 8000;
    if (length($raw) <= $max) { print $raw; exit 0; }
    sub head_utf8 {
      my ($s, $n) = @_; return $s if length($s) <= $n;
      my $c = $n;
      $c-- while $c > 0 && $c > $n - 4 && (ord(substr($s, $c, 1)) & 0xc0) == 0x80;
      substr($s, 0, $c);
    }
    sub tail_utf8 {
      my ($s, $n) = @_; return $s if length($s) <= $n;
      my $i = length($s) - $n;
      $i++ while $i < length($s) && $i < length($s) - $n + 4 && (ord(substr($s, $i, 1)) & 0xc0) == 0x80;
      substr($s, $i);
    }
    sub end_part { # the last bytes, from the start of a line if one begins early enough
      my ($n, $limit) = @_; my $t = tail_utf8($raw, $n);
      my $at = length($raw) - length($t); return $t if $at < 1;
      my $half = $at + length($t) / 2;
      $limit = $half unless defined $limit && $limit < $half;
      my $nl = index($raw, "\n", $at - 1) + 1;
      $nl && $nl <= $limit ? substr($raw, $nl) : $t;
    }
    sub fail_pos { # words that passing tests print too count only if nothing clearer is there
      my ($l, $weak) = @_;
      (my $c = $l) =~ s/\e\[[0-9;]*[A-Za-z]//g;
      return -1 if $c =~ /^\s*(?:ok\s|PASS\b|(?:✓|✔)\s)/;
      for my $re ($weak ? qr/(?:Exception|[a-z]Error|(?<![A-Za-z])Error|\berror\s+[A-Z]+[0-9]+|\b(?:error|fatal)(?:\[[^\]]+\])?):(?!\s*0(?:\s*[,;)]|\s*$))/ : (
        qr/^\s*(?:(?:FAIL(?:ED|URE)?|ERROR|FATAL)\b(?!\s*[:=]\s*0(?:\s*[,;)]|\s*$))|WRONG\b|not ok\b|---\s*FAIL\b|(?:✕|✖|✗|✘|×)\s|E\s{2,})/,
        qr/\b(?:AssertionError|Assertion\s+failed|assertion\b[^\n]{0,200}\bfailed|Traceback \(most recent call last\)|panicked at|panic:|(?:FAIL|FAILED|FAILURE|ERROR|FATAL):(?!\s*0(?:\s*[,;)]|\s*$)))/,
      )) {
        if ($l =~ $re) { return $-[0]; }
        if ($c =~ $re) { return 0; }
      }
      if ($c =~ /\bFAILED\s*$/ && $c !~ /(?:^|\s)0\s+FAILED\s*$/) {
        return $l =~ /\bFAILED\s*$/ ? $-[0] : 0;
      }
      return -1;
    }
    my @lines = split /(?<=\n)/, $raw;
    my ($off, $hit, $hit_off, $hit_pos, @offs) = (0, undef, 0, 0);
    for my $weak (0, 1) {
      last if defined $hit && length($raw) - $hit_off > 5000; # else the end shows it, often only a summary
      $off = 0;
      for my $i (0 .. $#lines) {
        $offs[$i] = $off;
        my $p = fail_pos($lines[$i], $weak);
        if ($p >= 0) { $hit = $i; $hit_off = $off; $hit_pos = $p; last; }
        $off += length($lines[$i]);
      }
    }
    if (!defined $hit) {
      my $tail = end_part($max - 40);
      my $om = length($raw) - length($tail);
      print "... [omitted $om bytes] ...\n" . $tail;
      exit 0;
    }
    my $start = $hit_off;
    for (my $j = $hit - 1; $j >= 0 && $j >= $hit - 2; $j--) {
      last if ($hit_off - $offs[$j]) > 500;
      $start = $offs[$j];
    }
    if ($hit_pos > 1800) {
      $start = $hit_off + $hit_pos - 200;
      $start = $hit_off if $start < $hit_off;
      $start++ while $start < length($raw) && (ord(substr($raw, $start, 1)) & 0xc0) == 0x80;
    }
    if (length($raw) - $start <= $max - 40) { # near the end: use all of the space for what came before it
      my $tail = end_part($max - 40, $start);
      print "... [omitted " . (length($raw) - length($tail)) . " bytes] ...\n" . $tail;
      exit 0;
    }
    my $lead = $start > 0 ? "... [omitted $start bytes] ...\n" : "";
    my $rest = substr($raw, $start);
    my $avail = $max - length($lead) - 45;
    my $hmax = int($avail / 3); # the first match is a guess, so the end gets more
    my $tmax = $avail - $hmax;
    my $head = head_utf8($rest, $hmax);
    my $min_end = ($hit_off + length($lines[$hit])) - $start;
    if ($min_end <= length($head) && $head =~ /\A(.*\n)/s && length($1) >= $min_end) {
      $head = $1;
    }
    my $tail = end_part($tmax);
    my $om = (length($raw) - length($tail)) - ($start + length($head));
    my $gap = ($head =~ /\n\z/ ? "" : "\n") . "... [omitted $om bytes] ...\n";
    print $lead . $head . $gap . $tail;
  '
}

for main in origin/HEAD origin/main origin/master; do git rev-parse -q --verify "refs/remotes/$main" >/dev/null && break; done

# Nothing to prove: all of it is on the default branch already, or it was green like this before
[ -n "$(git status --porcelain)" ] || ! git merge-base --is-ancestor HEAD "refs/remotes/$main" 2>/dev/null || exit 0
tree() { { git rev-parse HEAD; git diff --binary --no-ext-diff HEAD; git ls-files -o --exclude-standard -z | xargs -0 cksum
  git ls-files -o --exclude-standard -z | xargs -0 perl -e 'printf "%o %s\0", (lstat)[2] // 0, readlink($_) // "" for @ARGV'; } 2>&1 | git hash-object --stdin; }
now=$(tree)
[ "$now" != "$(cat "$state/green" 2>/dev/null)" ] || exit 0

log=$(mktemp) && step=$(mktemp) && used=$(mktemp) || exit 1
trap 'rm -f "$log" "$step" "$used"' EXIT
perl scripts/limit "$limit" sh -c '
  echo scripts/check.sh >"$1"; sh scripts/check.sh || exit $?
  [ ! -f scripts/try.sh ] || { echo scripts/try.sh >"$1"; sh scripts/try.sh >"$2" 2>&1; r=$?; cat "$2"; exit $r; }
' _ "$step" "$used" >"$log" 2>&1 </dev/null
result=$?
[ $result != 124 ] || cat "$used" >>"$log" # it was stopped before it could show this
ran=$(cat "$step" 2>/dev/null); : "${ran:=scripts/check.sh}"
if [ $result = 0 ]; then
  rm -f "$tries"; [ "$(tree)" != "$now" ] || echo "$now" >"$state/green"
  # Not forbidden, but nobody should have to find it in the diff
  gate=$({ git -c core.quotePath=false diff --no-renames --name-only "$main...HEAD"; git -c core.quotePath=false diff --no-renames --name-only HEAD; git -c core.quotePath=false ls-files -o --exclude-standard; } 2>/dev/null |
    grep -E '^((scripts/check\.sh|scripts/try\.sh|scripts/stop\.sh|scripts/limit|scripts/agent|scripts/land\.sh|scripts/upkeep\.sh|opencode\.json|AGENTS\.md|CLAUDE\.md|CODEOWNERS|docs/CODEOWNERS|REVIEW\.md|scripts/policy\.json|scripts/render-policy\.sh)$|(\.github|\.githooks|\.agents|\.claude|\.codex|\.gemini)/)' | LC_ALL=C sort -u | paste -sd ' ' -)
  {
    [ -z "$gate" ] || echo "The check is green, but this branch changes what decides that: $gate"
    [ ! -s "$used" ] || { echo "scripts/try.sh used it and ended with:"; tail -n 5 "$used" | tail -c 1000; }
  } >"$log"
  [ ! -s "$log" ] || say message '' <"$log"
  exit 0
fi
echo try >>"$tries"
n=$(wc -l <"$tries" | tr -d ' ')
if [ "$n" -gt 3 ]; then
  rm -f "$tries" # it can only be asked again after you wrote something, and then it gets three new tries
  say message "$ran is still red after three tries. This is not done." </dev/null
  exit 0
fi
if [ $result = 124 ]; then why="$ran did not finish in $limit seconds and was stopped. Find out what hangs before you raise the limit."
else why="$ran is red."; fi
hint=''
[ "$n" = 3 ] && hint=' Two fixes failed here. Before trying a third, state the assumption both shared and test whether it is true.'
excerpt <"$log" | say reason "$why$hint If the check itself is wrong or something is out of your reach, do not work around it, say what blocks you. Its output:
"
