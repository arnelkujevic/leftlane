# Read the effective rules on GitHub, even when the checkout is on another branch.
repo=$(git -C "$project" config remote.origin.url | perl -0777 -ne '
  print $1 if m{\A(?:https://github\.com/|ssh://git\@github\.com/|git\@github\.com:)([\w-]+/[\w.-]+?)(?:\.git)?/?$}')
[ -n "$repo" ] || { fail "team: GitHub origin required"; exit 1; }
api "repos/$repo" >"$tmp/repo" &&
  branch=$(jq -er '.default_branch | strings | select(length>0) | @uri' "$tmp/repo") ||
  { fail "team: default branch unknown"; exit 1; }
base=repos/$repo
api "$base/rules/branches/$branch" --paginate >"$tmp/pages" &&
  jq -es 'select(length>0 and all(.[]; type=="array")) | add' "$tmp/pages" >"$tmp/rules" ||
  { fail "team: effective rules unknown"; exit 1; }

rule() { jq -er "$1" "$tmp/rules" 2>/dev/null; }
if rule 'any(.[]; .type=="required_status_checks" and any(.parameters.required_status_checks[]; .context=="check"))' >/dev/null; then
  ok "required CI: check"
else fail "required CI: check missing"; fi
count=$(rule '[.[] | select(.type=="pull_request").parameters.required_approving_review_count | numbers] | max') || count=unknown
if [ "$count" -ge 1 ] 2>/dev/null; then ok "minimum approvals: $count"
else fail "minimum approvals: $count"; fi
if rule 'any(.[]; .type=="pull_request" and .parameters.dismiss_stale_reviews_on_push==true)' >/dev/null; then
  ok "stale approvals dismissed"
else fail "stale approvals: dismissal not required"; fi

coverage() {
  rule 'any(.[]; .type=="pull_request" and .parameters.require_code_owner_review==true)' >/dev/null || return 1
  api "$base/git/trees/$branch?recursive=1" >"$tmp/tree" &&
    jq -er 'select(.truncated==false) | .tree[] | select(.type=="blob").path |
      select(test("^((scripts|\\.(github|githooks|agents|claude|codex|gemini|grok))/|((AGENTS|CLAUDE|REVIEW)\\.md|opencode\\.json|CODEOWNERS|docs/CODEOWNERS)$)"))' "$tmp/tree" >"$tmp/files" || return 1
  for path in .github/CODEOWNERS CODEOWNERS docs/CODEOWNERS; do
    grep -qxF "$path" "$tmp/files" && break
  done
  grep -qxF "$path" "$tmp/files" &&
    api "$base/contents/$path?ref=$branch" -H 'Accept: application/vnd.github.raw+json' >"$tmp/owners" &&
    api "$base/codeowners/errors?ref=$branch" >"$tmp/errors" &&
    jq -e '.errors==[]' "$tmp/errors" >/dev/null || return 1
  # Only certify simple patterns. Later matches can remove ownership.
  perl -e '
    open my $fh, "<", shift or die;
    while (<$fh>) {
      s/#.*//; my ($pattern, @owners) = split; next unless defined $pattern;
      die if $pattern ne "*" && $pattern !~ m{^/[\w./-]+$};
      push @rules, [$pattern, scalar @owners];
    }
    while (<>) {
      chomp; my $owned = 0;
      for my $rule (@rules) {
        my ($p,$n) = @$rule;
        $owned = $n if $p eq "*" || $p eq "/$_" || index("/$_", $p =~ m{/$} ? $p : "$p/")==0;
      }
      print "$_\n" unless $owned;
    }' "$tmp/owners" "$tmp/files" >"$tmp/missing" 2>/dev/null
}
if ! coverage; then fail "owner coverage: unknown or owner review not required"
elif [ -s "$tmp/missing" ]; then fail "owner coverage missing: $(paste -sd ' ' "$tmp/missing")"
else ok "owner coverage: policy files require code owner review"; fi

# GitHub omits bypass_actors when the caller cannot see them.
if ids=$(rule 'select(length>0 and all(.[]; .ruleset_id | type=="number")) | map(.ruleset_id) | unique[]'); then
  for id in $ids; do
    if ! api "$base/rulesets/$id" >"$tmp/detail" ||
      ! jq -e '.bypass_actors | type=="array"' "$tmp/detail" >/dev/null; then
      fail "bypass permissions for ruleset $id: unknown"
    elif jq -e '.bypass_actors==[]' "$tmp/detail" >/dev/null; then
      ok "bypass permissions for ruleset $id: none"
    else fail "bypass permissions for ruleset $id: $(jq -r '.bypass_actors[] | [.actor_type,.bypass_mode] | join(" ")' "$tmp/detail")"; fi
  done
else fail "bypass permissions: unknown"; fi
[ "$bad" = 0 ]
