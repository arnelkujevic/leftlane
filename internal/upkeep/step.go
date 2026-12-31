package upkeep

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/judge"
	"github.com/arnelkujevic/leftlane/internal/publication"
	"github.com/arnelkujevic/leftlane/internal/publish"
	"github.com/arnelkujevic/leftlane/internal/runner"
)

const maxReviewRepairs = 2

// StepTicket is the ticket context every writer or repair receives.
type StepTicket struct {
	Number int
	Title  string
	Body   string
}

// StepClient provides the effects shared by ticket, PR repair, and cleanup jobs.
type StepClient interface {
	judge.Client
	publication.RemoteClient
	SplitClient
	LoadTicket(number int) (StepTicket, error)
	CommitCandidate(branch, subject string) (base, candidate, previous string, err error)
	RestoreCandidate(branch, revision string) error
	Diff(base, candidate string) (string, error)
	PostQuestion(issue, pr int, question string) error
}

// StepOptions contains the job input and its publication settings.
type StepOptions struct {
	Job          string
	Issue        int
	PRNumber     int
	Branch       string
	Title        string
	Body         string
	Prompt       string
	ReviewPrompt string
	Checks       []string
	StrictPaths  bool
	GitDir       string
	SplitDir     string
	ResumeSplit  bool
	Runner       *runner.Runner
	Client       StepClient
	Publish      publication.PublishOptions
}

// StepResult reports one job's review and publication state.
type StepResult struct {
	Action      string
	ReviewState string
	Repairs     int
	PRNumber    int
	Body        string
}

// RunStep runs one job through writing, checking, review, and the shared publish door.
func RunStep(ctx context.Context, opts StepOptions) (StepResult, error) {
	if opts.Client == nil || opts.Runner == nil {
		return StepResult{}, fmt.Errorf("step client and runner are required")
	}
	if opts.Publish.LockPath == "" {
		return StepResult{}, fmt.Errorf("ticket lock path is required")
	}
	lock, err := publication.AcquireTicketLock(opts.Publish.LockPath)
	if err != nil {
		return StepResult{}, err
	}
	defer func() { _ = lock.Close() }()
	if opts.Issue > 0 && opts.SplitDir == "" && opts.GitDir != "" {
		opts.SplitDir = splitDirectory(opts.GitDir, opts.Issue)
	}
	if opts.ResumeSplit {
		if opts.Issue <= 0 || opts.SplitDir == "" {
			return StepResult{}, fmt.Errorf("issue and split directory are required to resume an epic")
		}
		res, err := SplitEpic(opts.Issue, opts.SplitDir, opts.Client)
		return StepResult{Action: "epic_split", Body: strings.Join(res.Completed, "\n")}, err
	}

	var ticket StepTicket
	if opts.Issue > 0 {
		var err error
		ticket, err = opts.Client.LoadTicket(opts.Issue)
		if err != nil {
			return StepResult{}, fmt.Errorf("load ticket #%d: %w", opts.Issue, err)
		}
		if ticket.Number != opts.Issue {
			return StepResult{}, fmt.Errorf("loaded ticket #%d for requested ticket #%d", ticket.Number, opts.Issue)
		}
	}

	prompt := withTicket(opts.Prompt, ticket)
	written := opts.Runner.RunWriter(prompt)
	if written.ExitCode != 0 {
		return StepResult{}, fmt.Errorf("writer failed (%d): %s", written.ExitCode, strings.TrimSpace(written.Stderr))
	}
	if question := ownerQuestion(written.Stdout); question != "" {
		if opts.Issue <= 0 {
			return StepResult{}, fmt.Errorf("writer asked the owner without a ticket")
		}
		if err := postOwnerQuestion(opts.Client, opts.Issue, opts.PRNumber, question); err != nil {
			return StepResult{}, fmt.Errorf("post owner question: %w", err)
		}
		return StepResult{Action: "waiting", ReviewState: "not started"}, nil
	}
	if opts.Job == "ticket" && strings.Contains(written.Stdout, "Task:") {
		if opts.Issue <= 0 || opts.SplitDir == "" {
			return StepResult{}, fmt.Errorf("issue and split directory are required to split an epic")
		}
		tasks, err := ParseTasks(written.Stdout)
		if err != nil {
			return StepResult{}, err
		}
		if len(tasks) == 0 {
			return StepResult{}, fmt.Errorf("epic split answer did not contain tasks")
		}
		if err := SaveSplitState(opts.SplitDir, tasks); err != nil {
			return StepResult{}, err
		}
		res, err := SplitEpic(opts.Issue, opts.SplitDir, opts.Client)
		return StepResult{Action: "epic_split", Body: strings.Join(res.Completed, "\n")}, err
	}

	if opts.Branch == "" {
		return StepResult{}, fmt.Errorf("publication branch is required")
	}
	base, candidate, previous, err := opts.Client.CommitCandidate(opts.Branch, subject(written.Stdout, opts.Title))
	if err != nil {
		return StepResult{}, fmt.Errorf("commit candidate: %w", err)
	}
	if candidate == base {
		return StepResult{Action: "none"}, nil
	}
	var verified, lastVerified judge.Verified
	repairs := 0
	reviewState := "failed"
	reviewReason := ""
	for {
		checked, checkErr := judge.Check(ctx, judge.Options{
			Base: base, Candidate: candidate, Checks: opts.Checks, StrictPath: opts.StrictPaths,
		}, opts.Client)
		if checkErr != nil {
			if lastVerified.Valid() {
				if restoreErr := opts.Client.RestoreCandidate(opts.Branch, lastVerified.Candidate()); restoreErr != nil {
					return StepResult{}, fmt.Errorf("restore last checked candidate after repair failed (%v): %w", checkErr, restoreErr)
				}
				verified = lastVerified
				reviewState = "Important findings are still open"
				reviewReason = checkErr.Error()
				break
			}
			return StepResult{}, checkErr
		}
		verified = checked
		lastVerified = checked
		if opts.ReviewPrompt == "" {
			reviewState = "disabled"
			break
		}
		diff, err := opts.Client.Diff(base, candidate)
		if err != nil {
			return StepResult{}, fmt.Errorf("read candidate diff: %w", err)
		}
		reviewPrompt := withTicket(opts.ReviewPrompt, ticket) + "\n\nReturn exactly one JSON object with this shape: {\"findings\":[{\"severity\":\"important|nit|pre-existing\",\"path\":\"optional\",\"line\":0,\"message\":\"required\"}]}. Use an empty findings array for a clean review. Do not return prose outside JSON.\n\nChange:\n" + diff
		review := opts.Runner.RunReviewer(reviewPrompt)
		if review.ExitCode != 0 {
			reviewState = "failed"
			reviewReason = strings.TrimSpace(review.Stderr)
			if reviewReason == "" {
				reviewReason = fmt.Sprintf("reviewer exited %d", review.ExitCode)
			}
			break
		}
		verdict, err := runner.ParseReviewVerdict([]byte(review.Stdout))
		if err != nil {
			reviewState = "failed"
			reviewReason = "review failed: " + err.Error()
			break
		}
		important := importantFindings(verdict)
		if len(important) == 0 {
			reviewState = "clean"
			break
		}
		reviewState = "Important findings are still open"
		if repairs >= maxReviewRepairs {
			break
		}
		repairJSON, err := json.Marshal(important)
		if err != nil {
			return StepResult{}, err
		}
		fixed := opts.Runner.RunWriter("Repair only these Important findings, preserve all protected paths, and run no skipped checks.\n" + string(repairJSON))
		if fixed.ExitCode != 0 {
			reviewReason = fmt.Sprintf("repair failed (%d): %s", fixed.ExitCode, strings.TrimSpace(fixed.Stderr))
			if err := opts.Client.RestoreCandidate(opts.Branch, candidate); err != nil {
				return StepResult{}, fmt.Errorf("restore checked candidate after repair failure: %w", err)
			}
			break
		}
		if question := ownerQuestion(fixed.Stdout); question != "" {
			if err := postOwnerQuestion(opts.Client, opts.Issue, opts.PRNumber, question); err != nil {
				return StepResult{}, fmt.Errorf("post owner question: %w", err)
			}
			if err := opts.Client.RestoreCandidate(opts.Branch, verified.Candidate()); err != nil {
				return StepResult{}, fmt.Errorf("restore checked candidate after owner question: %w", err)
			}
			return StepResult{Action: "waiting", ReviewState: reviewState, Repairs: repairs}, nil
		}
		lastVerified := verified
		nextBase, nextCandidate, nextPrevious, err := opts.Client.CommitCandidate(opts.Branch, subject(fixed.Stdout, opts.Title))
		if err != nil {
			if restoreErr := opts.Client.RestoreCandidate(opts.Branch, lastVerified.Candidate()); restoreErr != nil {
				return StepResult{}, fmt.Errorf("commit repair failed (%v), restore failed: %w", err, restoreErr)
			}
			reviewReason = err.Error()
			break
		}
		if nextBase != base {
			if restoreErr := opts.Client.RestoreCandidate(opts.Branch, lastVerified.Candidate()); restoreErr != nil {
				return StepResult{}, fmt.Errorf("repair changed base from %s to %s, restore failed: %w", base, nextBase, restoreErr)
			}
			reviewReason = fmt.Sprintf("repair changed base from %s to %s", base, nextBase)
			break
		}
		candidate = nextCandidate
		if previous == "" {
			previous = nextPrevious
		}
		repairs++
	}

	body := reviewBody(opts.Body, reviewState, reviewReason, repairs)
	pubOpts := opts.Publish
	pubOpts.Lock = lock
	pubOpts.Branch = opts.Branch
	pubOpts.Title = opts.Title
	pubOpts.Body = body
	pubOpts.Previous = previous
	pubOpts.StrictPaths = opts.StrictPaths
	pubOpts.Client = opts.Client
	published, err := publish.Draft(pubOpts, verified)
	if err != nil {
		return StepResult{Action: "publish", ReviewState: reviewState, Repairs: repairs, Body: body}, err
	}
	return StepResult{Action: "published", ReviewState: reviewState, Repairs: repairs, PRNumber: published.PRNumber, Body: body}, nil
}

func withTicket(prompt string, issue StepTicket) string {
	if issue.Number == 0 {
		return prompt
	}
	return fmt.Sprintf("Ticket #%d: %s\n\n%s\n\n%s", issue.Number, issue.Title, issue.Body, prompt)
}

func ownerQuestion(answer string) string {
	answer = strings.TrimSpace(answer)
	if strings.HasPrefix(answer, "Question:") {
		return answer
	}
	return ""
}

func postOwnerQuestion(client StepClient, issue, pr int, question string) error {
	if issue <= 0 && pr <= 0 {
		return fmt.Errorf("owner question has no ticket or pull request")
	}
	return client.PostQuestion(issue, pr, question)
}

func subject(answer, fallback string) string {
	for _, line := range strings.Split(answer, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "Summary:"))
		if line != "" && !strings.HasPrefix(line, "#") {
			return line
		}
	}
	return fallback
}

func importantFindings(verdict runner.ReviewVerdict) []runner.ReviewFinding {
	var findings []runner.ReviewFinding
	for _, finding := range verdict.Findings {
		if finding.Severity == "important" {
			findings = append(findings, finding)
		}
	}
	return findings
}

func reviewBody(body, state, reason string, repairs int) string {
	var b strings.Builder
	b.WriteString(body)
	b.WriteString("\n\n## Second look\n\nReview: ")
	b.WriteString(state)
	if repairs > 0 {
		b.WriteString(fmt.Sprintf("\nRepairs kept: %d", repairs))
	}
	if reason != "" {
		b.WriteString("\n")
		b.WriteString(reason)
	}
	b.WriteByte('\n')
	return b.String()
}

func splitDirectory(gitDir string, issue int) string {
	return filepath.Join(gitDir, fmt.Sprintf("upkeep-split-%d", issue))
}
