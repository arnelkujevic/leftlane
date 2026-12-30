package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type repoInfo struct {
	DefaultBranch *string `json:"default_branch"`
}

type statusCheckEntry struct {
	Context string `json:"context"`
}

type ruleParameters struct {
	RequiredStatusChecks           []statusCheckEntry `json:"required_status_checks"`
	StrictRequiredStatusChecks     *bool              `json:"strict_required_status_checks_policy"`
	RequiredApprovingReviewCount   json.RawMessage    `json:"required_approving_review_count"`
	DismissStaleReviewsOnPush      *bool              `json:"dismiss_stale_reviews_on_push"`
	RequiredReviewThreadResolution *bool              `json:"required_review_thread_resolution"`
	RequireCodeOwnerReview         *bool              `json:"require_code_owner_review"`
}

type branchRule struct {
	Type       string          `json:"type"`
	RulesetID  json.RawMessage `json:"ruleset_id"`
	Parameters ruleParameters  `json:"parameters"`
}

type treeResponse struct {
	Truncated *bool       `json:"truncated"`
	Tree      []treeEntry `json:"tree"`
}

type treeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
}

type codeownersErrors struct {
	Errors json.RawMessage `json:"errors"`
}

type bypassActor struct {
	ActorType  string `json:"actor_type"`
	BypassMode string `json:"bypass_mode"`
}

type rulesetDetail struct {
	BypassActors json.RawMessage `json:"bypass_actors"`
}

var (
	policyFileRe        = regexp.MustCompile(`^((scripts|\.(github|githooks|agents|claude|codex|gemini|grok))/|((AGENTS|CLAUDE|REVIEW)\.md|opencode\.json|CODEOWNERS|docs/CODEOWNERS)$)`)
	codeownersPatternRe = regexp.MustCompile(`^/[\w./-]+$`)
)

// decodePaginatedRules decodes one or more concatenated JSON arrays returned
// by `gh api --paginate`. Any empty output, non-array page, malformed JSON, or
// trailing garbage fails closed.
func decodePaginatedRules(data []byte) ([]branchRule, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var all []branchRule
	pages := 0
	for {
		var raw json.RawMessage
		err := dec.Decode(&raw)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid paginated JSON: %w", err)
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '[' {
			return nil, fmt.Errorf("expected JSON array page")
		}
		var page []branchRule
		if err := json.Unmarshal(trimmed, &page); err != nil {
			return nil, fmt.Errorf("invalid rule page: %w", err)
		}
		pages++
		all = append(all, page...)
	}
	if pages == 0 {
		return nil, fmt.Errorf("no rule pages returned")
	}
	return all, nil
}

func parseJSONNumberInt(raw json.RawMessage) (int, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] == '"' || bytes.Equal(t, []byte("null")) || bytes.Equal(t, []byte("true")) || bytes.Equal(t, []byte("false")) {
		return 0, false
	}
	if n, err := strconv.Atoi(string(t)); err == nil {
		return n, true
	}
	var f float64
	if err := json.Unmarshal(t, &f); err != nil {
		return 0, false
	}
	if f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}

func parseRulesetIDs(rules []branchRule) ([]int, bool) {
	if len(rules) == 0 {
		return nil, false
	}
	seen := make(map[int]bool, len(rules))
	ids := make([]int, 0, len(rules))
	for _, r := range rules {
		id, ok := parseJSONNumberInt(r.RulesetID)
		if !ok {
			return nil, false
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, true
}

func hasRequiredCheck(rules []branchRule, context string) bool {
	for _, r := range rules {
		if r.Type != "required_status_checks" {
			continue
		}
		for _, sc := range r.Parameters.RequiredStatusChecks {
			if sc.Context == context {
				return true
			}
		}
	}
	return false
}

func maxApprovals(rules []branchRule) (int, bool) {
	found := false
	maxVal := 0
	for _, r := range rules {
		if r.Type != "pull_request" {
			continue
		}
		n, ok := parseJSONNumberInt(r.Parameters.RequiredApprovingReviewCount)
		if !ok {
			continue
		}
		if !found || n > maxVal {
			maxVal = n
			found = true
		}
	}
	return maxVal, found
}

func hasDismissStale(rules []branchRule) bool {
	for _, r := range rules {
		if r.Type == "pull_request" && r.Parameters.DismissStaleReviewsOnPush != nil && *r.Parameters.DismissStaleReviewsOnPush {
			return true
		}
	}
	return false
}

func hasCodeOwnerReview(rules []branchRule) bool {
	for _, r := range rules {
		if r.Type == "pull_request" && r.Parameters.RequireCodeOwnerReview != nil && *r.Parameters.RequireCodeOwnerReview {
			return true
		}
	}
	return false
}

type ownerRule struct {
	pattern string
	owners  int
}

// checkCodeOwnersMissing parses CODEOWNERS strictly (only "*" and "^/[\w./-]+$"
// are certified) and applies last-match ownership semantics.
func checkCodeOwnersMissing(ownersText []byte, files []string) ([]string, error) {
	var rules []ownerRule
	for _, line := range strings.Split(string(ownersText), "\n") {
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		pattern := fields[0]
		if pattern != "*" && !codeownersPatternRe.MatchString(pattern) {
			return nil, fmt.Errorf("unsupported CODEOWNERS pattern %q", pattern)
		}
		rules = append(rules, ownerRule{pattern: pattern, owners: len(fields) - 1})
	}
	var missing []string
	for _, f := range files {
		owned := 0
		full := "/" + f
		for _, r := range rules {
			prefix := r.pattern
			if !strings.HasSuffix(prefix, "/") {
				prefix += "/"
			}
			if r.pattern == "*" || r.pattern == full || strings.HasPrefix(full, prefix) {
				owned = r.owners
			}
		}
		if owned == 0 {
			missing = append(missing, f)
		}
	}
	return missing, nil
}

func (s *session) runTeam() int {
	originURL, code := s.runOut(s.project, "git", "config", "remote.origin.url")
	if code != 0 {
		s.fail("team: GitHub origin required", "")
		return 1
	}
	repo := ParseGitHubRepo(originURL)
	if repo == "" {
		s.fail("team: GitHub origin required", "")
		return 1
	}
	base := "repos/" + repo
	repoData, _, rc := s.api(base)
	if rc != 0 {
		s.fail("team: default branch unknown", "")
		return 1
	}
	var ri repoInfo
	if err := json.Unmarshal(repoData, &ri); err != nil || ri.DefaultBranch == nil || *ri.DefaultBranch == "" {
		s.fail("team: default branch unknown", "")
		return 1
	}
	branch := url.PathEscape(*ri.DefaultBranch)
	pages, _, rc := s.api(base+"/rules/branches/"+branch, "--paginate")
	if rc != 0 {
		s.fail("team: effective rules unknown", "")
		return 1
	}
	rules, err := decodePaginatedRules(pages)
	if err != nil {
		s.fail("team: effective rules unknown", "")
		return 1
	}

	if hasRequiredCheck(rules, "check") {
		s.ok("required CI: check")
	} else {
		s.fail("required CI: check missing", "")
	}

	if count, ok := maxApprovals(rules); ok && count >= 1 {
		s.ok(fmt.Sprintf("minimum approvals: %d", count))
	} else if ok {
		s.fail(fmt.Sprintf("minimum approvals: %d", count), "")
	} else {
		s.fail("minimum approvals: unknown", "")
	}

	if hasDismissStale(rules) {
		s.ok("stale approvals dismissed")
	} else {
		s.fail("stale approvals: dismissal not required", "")
	}

	missing, covOK := s.teamCoverage(base, branch, rules)
	if !covOK {
		s.fail("owner coverage: unknown or owner review not required", "")
	} else if len(missing) > 0 {
		s.fail("owner coverage missing: "+strings.Join(missing, " "), "")
	} else {
		s.ok("owner coverage: policy files require code owner review")
	}

	ids, ok := parseRulesetIDs(rules)
	if !ok {
		s.fail("bypass permissions: unknown", "")
	} else {
		for _, id := range ids {
			detailData, _, rc := s.api(fmt.Sprintf("%s/rulesets/%d", base, id))
			if rc != 0 {
				s.fail(fmt.Sprintf("bypass permissions for ruleset %d: unknown", id), "")
				continue
			}
			var d rulesetDetail
			if err := json.Unmarshal(detailData, &d); err != nil {
				s.fail(fmt.Sprintf("bypass permissions for ruleset %d: unknown", id), "")
				continue
			}
			raw := bytes.TrimSpace(d.BypassActors)
			if len(raw) == 0 || raw[0] != '[' {
				s.fail(fmt.Sprintf("bypass permissions for ruleset %d: unknown", id), "")
				continue
			}
			var actors []bypassActor
			if err := json.Unmarshal(raw, &actors); err != nil {
				s.fail(fmt.Sprintf("bypass permissions for ruleset %d: unknown", id), "")
				continue
			}
			if len(actors) == 0 {
				s.ok(fmt.Sprintf("bypass permissions for ruleset %d: none", id))
				continue
			}
			parts := make([]string, 0, len(actors))
			for _, a := range actors {
				parts = append(parts, a.ActorType+" "+a.BypassMode)
			}
			s.fail(fmt.Sprintf("bypass permissions for ruleset %d: %s", id, strings.Join(parts, "\n")), "")
		}
	}
	s.teamSecurity(base, repoData)
	fmt.Fprintf(s.stdout, "%d blocked, %d for you\n", s.bad, s.open)

	if s.bad == 0 {
		return 0
	}
	return 1
}

func (s *session) teamCoverage(base, branch string, rules []branchRule) ([]string, bool) {
	if !hasCodeOwnerReview(rules) {
		return nil, false
	}
	treeData, _, rc := s.api(base + "/git/trees/" + branch + "?recursive=1")
	if rc != 0 {
		return nil, false
	}
	var tr treeResponse
	if err := json.Unmarshal(treeData, &tr); err != nil || tr.Truncated == nil || *tr.Truncated {
		return nil, false
	}
	var files []string
	fileSet := make(map[string]bool)
	for _, entry := range tr.Tree {
		if entry.Type == "blob" && policyFileRe.MatchString(entry.Path) {
			files = append(files, entry.Path)
			fileSet[entry.Path] = true
		}
	}
	coPath := ""
	for _, candidate := range []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"} {
		if fileSet[candidate] {
			coPath = candidate
			break
		}
	}
	if coPath == "" {
		return nil, false
	}
	ownersData, _, rc := s.api(base+"/contents/"+coPath+"?ref="+branch, "-H", "Accept: application/vnd.github.raw+json")
	if rc != 0 {
		return nil, false
	}
	errData, _, rc := s.api(base + "/codeowners/errors?ref=" + branch)
	if rc != 0 {
		return nil, false
	}
	var ce codeownersErrors
	if err := json.Unmarshal(errData, &ce); err != nil {
		return nil, false
	}
	var errs []json.RawMessage
	rawErrs := bytes.TrimSpace(ce.Errors)
	if len(rawErrs) == 0 || rawErrs[0] != '[' || json.Unmarshal(rawErrs, &errs) != nil || len(errs) != 0 {
		return nil, false
	}
	missing, err := checkCodeOwnersMissing(ownersData, files)
	if err != nil {
		return nil, false
	}
	return missing, true
}
