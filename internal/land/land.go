// Package land validates pull request state, exact revision checks, and
// independent review status immediately before any SHA-bound merge attempt.
package land

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// DefaultRequiredCheck is the repository check context required before merging.
const DefaultRequiredCheck = "check"

// CheckEntry represents one entry in GitHub's statusCheckRollup array.
type CheckEntry struct {
	TypeName   string `json:"__typename"`
	Name       string `json:"name"`
	Context    string `json:"context"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	State      string `json:"state"`
}

func (c CheckEntry) checkName() string {
	if c.Name != "" {
		return c.Name
	}
	return c.Context
}

// PRState mirrors the authoritative PR JSON from `gh pr view`.
type PRState struct {
	Number            int          `json:"number"`
	URL               string       `json:"url"`
	State             string       `json:"state"`
	IsDraft           *bool        `json:"isDraft"`
	IsCrossRepository *bool        `json:"isCrossRepository"`
	ReviewDecision    string       `json:"reviewDecision"`
	BaseRefName       string       `json:"baseRefName"`
	HeadRefName       string       `json:"headRefName"`
	HeadRefOid        string       `json:"headRefOid"`
	StatusCheckRollup []CheckEntry `json:"statusCheckRollup"`
}

// ParsePRState strictly decodes PR JSON and rejects missing required fields.
func ParsePRState(data []byte) (PRState, error) {
	var pr PRState
	if len(strings.TrimSpace(string(data))) == 0 {
		return PRState{}, fmt.Errorf("empty pull request API response")
	}
	if err := json.Unmarshal(data, &pr); err != nil {
		return PRState{}, fmt.Errorf("invalid pull request API response: %w", err)
	}
	if pr.State == "" || pr.IsDraft == nil || pr.IsCrossRepository == nil || pr.BaseRefName == "" || pr.HeadRefName == "" || pr.HeadRefOid == "" {
		return PRState{}, fmt.Errorf("incomplete pull request API response")
	}
	return pr, nil
}

// CheckStatus summarizes the required check state on a PR's current head.
type CheckStatus int

const (
	CheckMissing CheckStatus = iota
	CheckPending
	CheckGreen
	CheckRed
)

// EvaluateRequiredCheck inspects only entries matching requiredCheck.
// Unrelated green checks never satisfy the required check.
func EvaluateRequiredCheck(checks []CheckEntry, requiredCheck string) CheckStatus {
	if requiredCheck == "" {
		requiredCheck = DefaultRequiredCheck
	}
	found := false
	pending := false
	for _, c := range checks {
		if c.checkName() != requiredCheck {
			continue
		}
		found = true
		concl := strings.ToUpper(c.Conclusion)
		state := strings.ToUpper(c.State)
		status := strings.ToUpper(c.Status)
		if concl == "FAILURE" || concl == "TIMED_OUT" || concl == "ERROR" || concl == "CANCELLED" || concl == "ACTION_REQUIRED" || concl == "STARTUP_FAILURE" ||
			state == "FAILURE" || state == "ERROR" {
			return CheckRed
		}
		if status == "COMPLETED" && concl == "SUCCESS" {
			continue
		}
		if state == "SUCCESS" && status == "" && concl == "" {
			continue
		}
		pending = true
	}
	if !found {
		return CheckMissing
	}
	if pending {
		return CheckPending
	}
	return CheckGreen
}

// ValidatePreMerge checks every safety invariant against the freshly-read PR
// state right before attempting a merge.
func ValidatePreMerge(pr PRState, expectedBase, expectedHead, requiredCheck string, requireApproval bool) error {
	if pr.State != "OPEN" {
		return fmt.Errorf("is %s", pr.State)
	}
	if pr.IsDraft == nil || *pr.IsDraft {
		return fmt.Errorf("is a draft")
	}
	if pr.IsCrossRepository == nil || *pr.IsCrossRepository {
		return fmt.Errorf("comes from a fork")
	}
	if expectedBase != "" && pr.BaseRefName != expectedBase {
		return fmt.Errorf("goes into %s, not %s", pr.BaseRefName, expectedBase)
	}
	if expectedHead != "" && pr.HeadRefOid != expectedHead {
		return fmt.Errorf("head changed from %s to %s", expectedHead, pr.HeadRefOid)
	}
	if pr.ReviewDecision == "CHANGES_REQUESTED" {
		return fmt.Errorf("a reviewer asked for changes")
	}
	if requireApproval && pr.ReviewDecision != "APPROVED" {
		rd := pr.ReviewDecision
		if rd == "" {
			rd = "MISSING"
		}
		return fmt.Errorf("independent approval required (got %s)", rd)
	}
	switch EvaluateRequiredCheck(pr.StatusCheckRollup, requiredCheck) {
	case CheckGreen:
		return nil
	case CheckRed:
		return fmt.Errorf("required check %q is red", requiredCheckOrDefault(requiredCheck))
	case CheckPending:
		return fmt.Errorf("required check %q is still pending", requiredCheckOrDefault(requiredCheck))
	default:
		return fmt.Errorf("required check %q is missing", requiredCheckOrDefault(requiredCheck))
	}
}

func requiredCheckOrDefault(name string) string {
	if name == "" {
		return DefaultRequiredCheck
	}
	return name
}

// Client abstracts GitHub PR reads, base tip reads, and SHA-bound merges.
type Client interface {
	FetchPR(number int) (PRState, error)
	BaseTip(baseBranch string) (string, error)
	Integrate(pr PRState, baseTip string) (newHead string, err error)
	Merge(number int, method, matchHeadSHA string) error
}

// LandOptions configures one explicit landing attempt.
type LandOptions struct {
	PR              int
	BaseBranch      string
	Method          string // merge, squash, rebase
	RequiredCheck   string
	RequireApproval bool
	Client          Client
}

// LandResult records outcome and telemetry for one landing attempt.
type LandResult struct {
	Merged     bool
	HeadSHA    string
	APICalls   int
	MergeCalls int
	Elapsed    time.Duration
}

// Land executes explicit PR landing: initial read, integration, final
// authoritative re-read (state, head, base tip, approval, required check),
// and a single SHA-bound merge call only if every invariant holds.
func Land(opts LandOptions) (LandResult, error) {
	t0 := time.Now()
	res := LandResult{}
	if opts.Client == nil {
		return res, fmt.Errorf("client is required")
	}
	method := opts.Method
	if method == "" {
		method = "merge"
	}
	if method != "merge" && method != "squash" && method != "rebase" {
		return res, fmt.Errorf("invalid merge method %q", method)
	}
	reqCheck := requiredCheckOrDefault(opts.RequiredCheck)

	// Initial read & pre-integration checks.
	pr, err := opts.Client.FetchPR(opts.PR)
	res.APICalls++
	if err != nil {
		res.Elapsed = time.Since(t0)
		return res, fmt.Errorf("cannot read PR #%d: %w", opts.PR, err)
	}
	if pr.State != "OPEN" {
		res.Elapsed = time.Since(t0)
		return res, fmt.Errorf("is %s", pr.State)
	}
	if pr.IsDraft == nil || *pr.IsDraft {
		res.Elapsed = time.Since(t0)
		return res, fmt.Errorf("is a draft")
	}
	if pr.IsCrossRepository == nil || *pr.IsCrossRepository {
		res.Elapsed = time.Since(t0)
		return res, fmt.Errorf("comes from a fork")
	}
	if opts.BaseBranch != "" && pr.BaseRefName != opts.BaseBranch {
		res.Elapsed = time.Since(t0)
		return res, fmt.Errorf("goes into %s, not %s", pr.BaseRefName, opts.BaseBranch)
	}
	if pr.ReviewDecision == "CHANGES_REQUESTED" {
		res.Elapsed = time.Since(t0)
		return res, fmt.Errorf("a reviewer asked for changes")
	}

	baseTip, err := opts.Client.BaseTip(opts.BaseBranch)
	res.APICalls++
	if err != nil || baseTip == "" {
		res.Elapsed = time.Since(t0)
		return res, fmt.Errorf("cannot read base tip for %s", opts.BaseBranch)
	}

	expectedHead, err := opts.Client.Integrate(pr, baseTip)
	if err != nil {
		res.Elapsed = time.Since(t0)
		return res, err
	}

	// Authoritative re-read immediately before merging (catches moved base,
	// new head, lost/dismissed approval, red/missing/unrelated checks).
	freshPR, err := opts.Client.FetchPR(opts.PR)
	res.APICalls++
	if err != nil {
		res.Elapsed = time.Since(t0)
		return res, fmt.Errorf("cannot re-read PR #%d before merge: %w", opts.PR, err)
	}
	if err := ValidatePreMerge(freshPR, opts.BaseBranch, expectedHead, reqCheck, opts.RequireApproval); err != nil {
		res.Elapsed = time.Since(t0)
		return res, err
	}
	freshBaseTip, err := opts.Client.BaseTip(opts.BaseBranch)
	res.APICalls++
	if err != nil || freshBaseTip != baseTip {
		res.Elapsed = time.Since(t0)
		return res, fmt.Errorf("%s moved in the meantime", opts.BaseBranch)
	}

	res.MergeCalls++
	res.HeadSHA = expectedHead
	if err := opts.Client.Merge(opts.PR, method, expectedHead); err != nil {
		res.Elapsed = time.Since(t0)
		return res, err
	}
	res.Merged = true
	res.Elapsed = time.Since(t0)
	return res, nil
}
