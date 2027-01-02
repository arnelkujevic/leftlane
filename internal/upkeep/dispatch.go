package upkeep

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/runner"
	"github.com/arnelkujevic/leftlane/internal/ticket"
)

// OpenPRItem mirrors the JSON returned by `gh pr list --json number,headRefName,isCrossRepository,statusCheckRollup,reviews`.
type OpenPRItem struct {
	Number            int    `json:"number"`
	HeadRefName       string `json:"headRefName"`
	IsCrossRepository bool   `json:"isCrossRepository"`
	StatusCheckRollup []struct {
		Conclusion string `json:"conclusion"`
		State      string `json:"state"`
		Status     string `json:"status"`
	} `json:"statusCheckRollup"`
	Reviews []struct {
		Author struct {
			Login string `json:"login"`
		} `json:"author"`
	} `json:"reviews"`
}

// PrioritizedPR is one candidate PR chosen ahead of new tickets.
type PrioritizedPR struct {
	Number   int
	Head     string
	Issue    int    // issue loaded for ticket/<number> repairs and review replies
	Kind     string // "red" or "review"
	Priority int    // 0 = red, 1 = review
}

var upkeepBranchRe = regexp.MustCompile(`^(ticket|upkeep)/`)

func issueFromBranch(branch string) int {
	if !strings.HasPrefix(branch, "ticket/") {
		return 0
	}
	issue, _ := strconv.Atoi(strings.TrimPrefix(branch, "ticket/"))
	return issue
}

// PrioritizePRs selects open non-cross-repo ticket/upkeep PRs needing repair
// (priority 0) ahead of PRs with owner reviews and no pending checks (priority 1).
func PrioritizePRs(prs []OpenPRItem, owner string) []PrioritizedPR {
	var out []PrioritizedPR
	for _, pr := range prs {
		if pr.IsCrossRepository || !upkeepBranchRe.MatchString(pr.HeadRefName) {
			continue
		}
		isRed := false
		isPending := false
		for _, chk := range pr.StatusCheckRollup {
			if chk.Conclusion == "FAILURE" || chk.Conclusion == "TIMED_OUT" || chk.Conclusion == "ERROR" ||
				chk.State == "FAILURE" || chk.State == "TIMED_OUT" || chk.State == "ERROR" {
				isRed = true
				break
			}
			if chk.Status == "IN_PROGRESS" || chk.Status == "QUEUED" || chk.Status == "PENDING" ||
				chk.State == "IN_PROGRESS" || chk.State == "QUEUED" || chk.State == "PENDING" {
				isPending = true
			}
		}
		if isRed {
			out = append(out, PrioritizedPR{
				Number:   pr.Number,
				Head:     pr.HeadRefName,
				Issue:    issueFromBranch(pr.HeadRefName),
				Kind:     "red",
				Priority: 0,
			})
			continue
		}
		if isPending {
			continue
		}
		hasOwnerReview := false
		for _, rev := range pr.Reviews {
			if rev.Author.Login == owner {
				hasOwnerReview = true
				break
			}
		}
		if hasOwnerReview {
			out = append(out, PrioritizedPR{
				Number:   pr.Number,
				Head:     pr.HeadRefName,
				Issue:    issueFromBranch(pr.HeadRefName),
				Kind:     "review",
				Priority: 1,
			})
		}
	}
	slices.SortStableFunc(out, func(a, b PrioritizedPR) int {
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		return 0
	})
	return out
}

// PrioritizePRsJSON decodes `gh pr list` JSON and formats lines matching upkeep.sh.
func PrioritizePRsJSON(data []byte, owner string) ([]PrioritizedPR, error) {
	var prs []OpenPRItem
	if err := json.Unmarshal(data, &prs); err != nil {
		return nil, err
	}
	return PrioritizePRs(prs, owner), nil
}

// DispatchClient abstracts GitHub and runner calls for Dispatch.
type DispatchClient interface {
	ticket.Client
	ListOpenPRs(owner string) ([]OpenPRItem, error)
	LastOwnerPRComment(pr int, owner string) (string, error)
	RepairAttempts(headBranch string) (int, error)
	StartPRJob(pr PrioritizedPR) error
	StartTicketWriter(issue int) error
	ResumeEpicSplit(issue int) error
	RunCleanup(dry bool) error
	RunPreflight() (int, string)
}

// DispatchOptions configures one upkeep dispatcher decision.
type DispatchOptions struct {
	Job       string // "ticket", "cleanup", "review-preflight"
	Owner     string
	Requested int // explicit ticket number (0 = queue mode)
	Dry       bool
	GitDir    string
	Client    DispatchClient
	Runner    *runner.Runner
}

// DispatchResult reports the single action taken by Dispatch.
type DispatchResult struct {
	Action    string // "preflight", "cleanup", "pr_red", "pr_review", "ticket", "epic_resume", "none"
	Target    int
	Reason    string
	ExitCode  int
	APICalls  int
	ModelRuns int
}

// Dispatch enforces job validation, dry-run zero-write isolation, PR repair and
// review prioritization over new tickets, and resumable epic dispatch.
func Dispatch(opts DispatchOptions) (DispatchResult, error) {
	if opts.Job == "review-preflight" {
		if opts.Client == nil {
			return DispatchResult{ExitCode: 2}, fmt.Errorf("client is required")
		}
		code, label := opts.Client.RunPreflight()
		return DispatchResult{Action: "preflight", Reason: label, ExitCode: code}, nil
	}
	if opts.Job != "ticket" && opts.Job != "cleanup" {
		return DispatchResult{ExitCode: 2}, fmt.Errorf("unsupported job %q", opts.Job)
	}
	if opts.Dry && opts.Requested > 0 {
		return DispatchResult{ExitCode: 2}, fmt.Errorf("DRY cannot take a ticket number")
	}
	if opts.Client == nil {
		return DispatchResult{ExitCode: 2}, fmt.Errorf("client is required")
	}
	if opts.Dry {
		if err := opts.Client.RunCleanup(true); err != nil {
			return DispatchResult{ExitCode: 1}, err
		}
		return DispatchResult{Action: "cleanup", Reason: "dry-run", ExitCode: 0}, nil
	}

	calls := 0
	// Prioritize open red or reviewed PRs before starting any fresh ticket writer.
	prs, err := opts.Client.ListOpenPRs(opts.Owner)
	calls++
	if err != nil {
		return DispatchResult{ExitCode: 2, APICalls: calls}, err
	}
	for _, cand := range PrioritizePRs(prs, opts.Owner) {
		if cand.Kind == "red" {
			attempts, err := opts.Client.RepairAttempts(cand.Head)
			if err != nil {
				return DispatchResult{ExitCode: 2, APICalls: calls}, err
			}
			if attempts >= 3 {
				continue
			}
		}
		said, err := opts.Client.LastOwnerPRComment(cand.Number, opts.Owner)
		calls++
		if err != nil {
			return DispatchResult{ExitCode: 2, APICalls: calls}, err
		}
		if strings.HasPrefix(said, "Question:") {
			continue
		}
		if err := opts.Client.StartPRJob(cand); err != nil {
			return DispatchResult{ExitCode: 1, APICalls: calls}, err
		}
		act := "pr_review"
		if cand.Kind == "red" {
			act = "pr_red"
		}
		return DispatchResult{Action: act, Target: cand.Number, ExitCode: 0, APICalls: calls, ModelRuns: 1}, nil
	}

	if opts.Job == "cleanup" {
		if err := opts.Client.RunCleanup(false); err != nil {
			return DispatchResult{ExitCode: 1, APICalls: calls}, err
		}
		return DispatchResult{Action: "cleanup", ExitCode: 0, APICalls: calls, ModelRuns: 1}, nil
	}

	// Ticket mode: reuse internal/ticket.Select.
	sel, err := ticket.Select(ticket.SelectOptions{
		Owner:     opts.Owner,
		Requested: opts.Requested,
		GitDir:    opts.GitDir,
		Client:    opts.Client,
	})
	if err != nil {
		return DispatchResult{ExitCode: 2, APICalls: calls}, err
	}
	if sel.Number == 0 {
		reason := sel.Reason
		code := 0
		if reason == "" {
			reason = "no ticket to do"
		} else {
			code = 1
		}
		return DispatchResult{Action: "none", Reason: reason, ExitCode: code, APICalls: calls}, nil
	}
	if sel.ResumingEpic {
		if err := opts.Client.ResumeEpicSplit(sel.Number); err != nil {
			return DispatchResult{Action: "epic_resume", Target: sel.Number, ExitCode: 1, APICalls: calls}, err
		}
		return DispatchResult{Action: "epic_resume", Target: sel.Number, ExitCode: 0, APICalls: calls}, nil
	}
	if err := opts.Client.StartTicketWriter(sel.Number); err != nil {
		return DispatchResult{Action: "ticket", Target: sel.Number, ExitCode: 1, APICalls: calls}, err
	}
	return DispatchResult{Action: "ticket", Target: sel.Number, ExitCode: 0, APICalls: calls, ModelRuns: 1}, nil
}
