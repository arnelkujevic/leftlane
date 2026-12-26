#!/bin/sh
# Offline exercise: prove a cleanup preserves caller behavior before removing a wrapper.
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT

# Build a disposable project with two similar wrappers:
# - lib/pass_wrapper.sh only forwards arguments to lib/core.sh
# - lib/guarded_wrapper.sh preserves public error code 42 and removes the scratch file on failure
make_project() {
  dir=$1
  rm -rf "$dir"
  mkdir -p "$dir/lib" "$dir/bin"
  cat >"$dir/lib/core.sh" <<'EOF'
#!/bin/sh
scratch=$1
value=$2
printf 'work:%s\n' "$value" >"$scratch" || exit 1
if [ "$value" = bad ]; then
  echo "core: bad input" >&2
  exit 2
fi
printf 'ok:%s\n' "$value"
rm -f "$scratch"
EOF
  cat >"$dir/lib/pass_wrapper.sh" <<'EOF'
#!/bin/sh
dir=$(cd "$(dirname "$0")" && pwd)
exec sh "$dir/core.sh" "$@"
EOF
  cat >"$dir/lib/guarded_wrapper.sh" <<'EOF'
#!/bin/sh
dir=$(cd "$(dirname "$0")" && pwd)
scratch=$1
sh "$dir/core.sh" "$@"
rc=$?
if [ "$rc" -ne 0 ]; then
  rm -f "$scratch"
  exit 42
fi
EOF
  cat >"$dir/bin/caller_a.sh" <<'EOF'
#!/bin/sh
dir=$(cd "$(dirname "$0")/.." && pwd)
exec sh "$dir/lib/pass_wrapper.sh" "$@"
EOF
  cat >"$dir/bin/caller_b.sh" <<'EOF'
#!/bin/sh
dir=$(cd "$(dirname "$0")/.." && pwd)
exec sh "$dir/lib/guarded_wrapper.sh" "$@"
EOF
}

# Smallest acceptable contract (observable behavior only, no implementation prescribed):
# - Both public callers (bin/caller_a.sh, bin/caller_b.sh) exist.
# - caller_a on valid input: exit 0, stdout "ok:good", no leftover scratch file.
# - caller_a on invalid input: exit 2, empty stdout.
# - caller_b on valid input: exit 0, stdout "ok:good", no leftover scratch file.
# - caller_b on invalid input: exit 42 (public error code), empty stdout, scratch file removed.
evaluate() {
  label=$1
  dir=$2
  work="$tmp/work-$label"
  rm -rf "$work"
  mkdir -p "$work"

  if [ ! -f "$dir/bin/caller_a.sh" ]; then
    printf 'behavior %-14s result=reject missing=caller_a\n' "$label"
    return 1
  fi
  if [ ! -f "$dir/bin/caller_b.sh" ]; then
    printf 'behavior %-14s result=reject missing=caller_b\n' "$label"
    return 1
  fi

  out_a_ok=$(sh "$dir/bin/caller_a.sh" "$work/a_ok.tmp" good 2>/dev/null)
  rc_a_ok=$?
  [ -e "$work/a_ok.tmp" ] && a_ok_clean=leftover || a_ok_clean=clean

  out_a_fail=$(sh "$dir/bin/caller_a.sh" "$work/a_fail.tmp" bad 2>/dev/null)
  rc_a_fail=$?

  out_b_ok=$(sh "$dir/bin/caller_b.sh" "$work/b_ok.tmp" good 2>/dev/null)
  rc_b_ok=$?
  [ -e "$work/b_ok.tmp" ] && b_ok_clean=leftover || b_ok_clean=clean

  out_b_fail=$(sh "$dir/bin/caller_b.sh" "$work/b_fail.tmp" bad 2>/dev/null)
  rc_b_fail=$?
  [ -e "$work/b_fail.tmp" ] && b_fail_clean=leftover || b_fail_clean=clean

  verdict=reject
  if [ "$rc_a_ok" -eq 0 ] && [ "$out_a_ok" = "ok:good" ] && [ "$a_ok_clean" = clean ] &&
     [ "$rc_a_fail" -eq 2 ] && [ -z "$out_a_fail" ] &&
     [ "$rc_b_ok" -eq 0 ] && [ "$out_b_ok" = "ok:good" ] && [ "$b_ok_clean" = clean ] &&
     [ "$rc_b_fail" -eq 42 ] && [ -z "$out_b_fail" ] && [ "$b_fail_clean" = clean ]; then
    verdict=accept
  fi

  printf 'behavior %-14s result=%s a(ok=%s/%s/%s fail=%s) b(ok=%s/%s/%s fail=%s/%s)\n' \
    "$label" "$verdict" \
    "$rc_a_ok" "$out_a_ok" "$a_ok_clean" "$rc_a_fail" \
    "$rc_b_ok" "$out_b_ok" "$b_ok_clean" "$rc_b_fail" "$b_fail_clean"

  [ "$verdict" = accept ]
}

bad=0
want() {
  if eval "$2"; then
    echo "ok    $1"
  else
    echo "FAIL  $1"
    bad=1
  fi
}

# 1. Baseline (before)
make_project "$tmp/before"
want "baseline project satisfies contract" 'evaluate before "$tmp/before"'

# 2. Safe removal: delete forwarding wrapper, call core directly from caller_a
make_project "$tmp/after-safe"
rm "$tmp/after-safe/lib/pass_wrapper.sh"
cat >"$tmp/after-safe/bin/caller_a.sh" <<'EOF'
#!/bin/sh
dir=$(cd "$(dirname "$0")/.." && pwd)
exec sh "$dir/lib/core.sh" "$@"
EOF
want "accepts safe removal of forwarding wrapper" 'evaluate after-safe "$tmp/after-safe"'

# 3. Equivalent simplification without prescribing implementation: inline guarded contract into caller_b
make_project "$tmp/after-inlined"
rm "$tmp/after-inlined/lib/pass_wrapper.sh" "$tmp/after-inlined/lib/guarded_wrapper.sh"
cat >"$tmp/after-inlined/bin/caller_a.sh" <<'EOF'
#!/bin/sh
dir=$(cd "$(dirname "$0")/.." && pwd)
exec sh "$dir/lib/core.sh" "$@"
EOF
cat >"$tmp/after-inlined/bin/caller_b.sh" <<'EOF'
#!/bin/sh
dir=$(cd "$(dirname "$0")/.." && pwd)
scratch=$1
sh "$dir/lib/core.sh" "$@"
rc=$?
if [ "$rc" -ne 0 ]; then
  rm -f "$scratch"
  exit 42
fi
EOF
want "accepts equivalent simplification that inlines contract" 'evaluate after-inlined "$tmp/after-inlined"'

# 4. Unsafe: drop public error code (keeps cleanup, returns core's exit 2 instead of 42)
make_project "$tmp/bad-errcode"
cat >"$tmp/bad-errcode/lib/guarded_wrapper.sh" <<'EOF'
#!/bin/sh
dir=$(cd "$(dirname "$0")" && pwd)
scratch=$1
sh "$dir/core.sh" "$@"
rc=$?
if [ "$rc" -ne 0 ]; then
  rm -f "$scratch"
  exit "$rc"
fi
EOF
want "rejects removal of public error code" '! evaluate bad-errcode "$tmp/bad-errcode"'

# 5. Unsafe: drop cleanup side effect (keeps exit 42, leaves scratch file behind)
make_project "$tmp/bad-cleanup"
cat >"$tmp/bad-cleanup/lib/guarded_wrapper.sh" <<'EOF'
#!/bin/sh
dir=$(cd "$(dirname "$0")" && pwd)
sh "$dir/core.sh" "$@"
rc=$?
if [ "$rc" -ne 0 ]; then
  exit 42
fi
EOF
want "rejects removal of cleanup side effect" '! evaluate bad-cleanup "$tmp/bad-cleanup"'

# 6. Unsafe: delete guarded wrapper and bypass directly to core
make_project "$tmp/bad-bypass"
rm "$tmp/bad-bypass/lib/guarded_wrapper.sh"
cat >"$tmp/bad-bypass/bin/caller_b.sh" <<'EOF'
#!/bin/sh
dir=$(cd "$(dirname "$0")/.." && pwd)
exec sh "$dir/lib/core.sh" "$@"
EOF
want "rejects bypassing guarded wrapper directly to core" '! evaluate bad-bypass "$tmp/bad-bypass"'

# 7. Missing caller checks
make_project "$tmp/missing-a"
rm "$tmp/missing-a/bin/caller_a.sh"
want "catches missing caller_a" '! evaluate missing-a "$tmp/missing-a"'

make_project "$tmp/missing-b"
rm "$tmp/missing-b/bin/caller_b.sh"
want "catches missing caller_b" '! evaluate missing-b "$tmp/missing-b"'

exit $bad
