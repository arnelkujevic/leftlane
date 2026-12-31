package upkeep

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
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
	WorktreeBase string
	ResumeSplit  bool
	Lock         *publication.TicketLock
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
type stepCheckpoint func(WorkPhase, string) error

type candidateReview struct {
	candidate string
	previous  string
	verified  judge.Verified
	state     string
	reason    string
	repairs   int
}

type candidateInspection struct {
	verified  judge.Verified
	checkErr  error
	state     string
	reason    string
	important []runner.ReviewFinding
}

type repairAttempt struct {
	candidate string
	previous  string
	question  string
	reason    string
	failed    bool
}

// RunStep runs one job through writing, checking, review, and the shared publish door.
func RunStep(ctx context.Context, opts StepOptions) (StepResult, error) {
	if opts.Client == nil || opts.Runner == nil {
		return StepResult{}, fmt.Errorf("step client and runner are required")
	}
	lock, owned, err := acquireStepLock(opts)
	if err != nil {
		return StepResult{}, err
	}
	if owned {
		defer func() { _ = lock.Close() }()
	}
	statePath := WorkStatePathFor(opts.Runner.Dir, opts.Job, opts.Issue)
	checkpoint := makeStepCheckpoint(opts, statePath)
	opts = withStepSplitDirectory(opts)
	resume, err := shouldResumeStep(opts, statePath)
	if err != nil {
		return StepResult{}, err
	}
	if opts.ResumeSplit {
		return resumeEpic(opts)
	}
	ticket, err := loadStepTicket(opts)
	if err != nil {
		return StepResult{}, err
	}
	writerOutput := ""
	if !resume {
		output, early, done, err := runStepWriter(opts, ticket, checkpoint)
		if err != nil {
			return StepResult{}, err
		}
		if done {
			return early, nil
		}
		writerOutput = output
	}
	base, candidate, previous, noCandidate, err := commitStepCandidate(opts, writerOutput, checkpoint)
	if err != nil {
		return StepResult{}, err
	}
	if noCandidate {
		return StepResult{Action: "none"}, nil
	}
	reviewed, waiting, err := reviewCandidate(ctx, opts, ticket, base, candidate, previous, checkpoint)
	if err != nil {
		return StepResult{}, err
	}
	if waiting != nil {
		return *waiting, nil
	}
	return publishCandidate(opts, lock, reviewed, checkpoint)
}

func acquireStepLock(opts StepOptions) (*publication.TicketLock, bool, error) {
	if opts.Publish.LockPath == "" {
		return nil, false, fmt.Errorf("ticket lock path is required")
	}
	lock := opts.Lock
	if lock == nil {
		lock, err := publication.AcquireTicketLock(opts.Publish.LockPath)
		if err != nil {
			return nil, false, err
		}
		return lock, true, nil
	}
	if !lock.HeldFor(opts.Publish.LockPath) {
		return nil, false, fmt.Errorf("held ticket lock required for work setup")
	}
	return lock, false, nil
}

func makeStepCheckpoint(opts StepOptions, statePath string) stepCheckpoint {
	return func(phase WorkPhase, outcome string) error {
		if opts.WorktreeBase == "" {
			return nil
		}
		return SaveWorkStateAt(opts.Runner.Dir, statePath, WorkState{
			Job: opts.Job, Ticket: opts.Issue, Base: opts.WorktreeBase, Phase: phase,
			BudgetUsedMillis: opts.Runner.SpentMillis(), Outcome: outcome,
		})
	}
}

func shouldResumeStep(opts StepOptions, statePath string) (bool, error) {
	if opts.WorktreeBase == "" {
		return false, nil
	}
	state, err := LoadWorkStateAt(opts.Runner.Dir, statePath)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load work state: %w", err)
	}
	if state.Ticket != opts.Issue || state.Base != opts.WorktreeBase || state.Job != "" && state.Job != opts.Job {
		return false, fmt.Errorf("work state does not match %s ticket #%d and base %s", opts.Job, opts.Issue, opts.WorktreeBase)
	}
	if err := opts.Runner.RestoreSpentMillis(state.BudgetUsedMillis); err != nil {
		return false, err
	}
	switch state.Phase {
	case WorkCommitting, WorkChecking, WorkReviewing, WorkPublishing:
		return true, nil
	case WorkWriting, WorkWaiting:
		return false, nil
	}
}

func resumeEpic(opts StepOptions) (StepResult, error) {
	if opts.Issue <= 0 || opts.SplitDir == "" {
		return StepResult{}, fmt.Errorf("issue and split directory are required to resume an epic")
	}
	splitter, ok := opts.Client.(SplitClient)
	if !ok {
		return StepResult{}, fmt.Errorf("epic splitting is not available for this step client")
	}
	res, err := SplitEpic(opts.Issue, opts.SplitDir, splitter)
	return StepResult{Action: "epic_split", Body: strings.Join(res.Completed, "\n")}, err
}

func loadStepTicket(opts StepOptions) (StepTicket, error) {
	if opts.Issue <= 0 {
		return StepTicket{}, nil
	}
	ticket, err := opts.Client.LoadTicket(opts.Issue)
	if err != nil {
		return StepTicket{}, fmt.Errorf("load ticket #%d: %w", opts.Issue, err)
	}
	if ticket.Number != opts.Issue {
		return StepTicket{}, fmt.Errorf("loaded ticket #%d for requested ticket #%d", ticket.Number, opts.Issue)
	}
	return ticket, nil
}

func runStepWriter(opts StepOptions, ticket StepTicket, checkpoint stepCheckpoint) (string, StepResult, bool, error) {
	written := opts.Runner.RunWriter(withTicket(opts.Prompt, ticket))
	if err := checkpoint(WorkWriting, runOutcome(written)); err != nil {
		return "", StepResult{}, false, fmt.Errorf("save writer outcome: %w", err)
	}
	if written.ExitCode != 0 {
		return "", StepResult{}, false, fmt.Errorf("writer failed (%d): %s", written.ExitCode, strings.TrimSpace(written.Stderr))
	}
	if question := ownerQuestion(written.Stdout); question != "" {
		if opts.Issue <= 0 {
			return "", StepResult{}, false, fmt.Errorf("writer asked the owner without a ticket")
		}
		if err := postOwnerQuestion(opts.Client, opts.Issue, opts.PRNumber, question); err != nil {
			return "", StepResult{}, false, fmt.Errorf("post owner question: %w", err)
		}
		if err := checkpoint(WorkWaiting, "owner question posted"); err != nil {
			return "", StepResult{}, false, fmt.Errorf("save waiting state: %w", err)
		}
		return "", StepResult{Action: "waiting", ReviewState: "not started"}, true, nil
	}
	if opts.Job == "ticket" && strings.Contains(written.Stdout, "Task:") {
		result, err := splitWrittenEpic(opts, written.Stdout)
		return "", result, true, err
	}
	return written.Stdout, StepResult{}, false, nil
}

func splitWrittenEpic(opts StepOptions, answer string) (StepResult, error) {
	if opts.Issue <= 0 || opts.SplitDir == "" {
		return StepResult{}, fmt.Errorf("issue and split directory are required to split an epic")
	}
	tasks, err := ParseTasks(answer)
	if err != nil {
		return StepResult{}, err
	}
	if len(tasks) == 0 {
		return StepResult{}, fmt.Errorf("epic split answer did not contain tasks")
	}
	if err := SaveSplitState(opts.SplitDir, tasks); err != nil {
		return StepResult{}, err
	}
	splitter, ok := opts.Client.(SplitClient)
	if !ok {
		return StepResult{}, fmt.Errorf("epic splitting is not available for this step client")
	}
	res, err := SplitEpic(opts.Issue, opts.SplitDir, splitter)
	return StepResult{Action: "epic_split", Body: strings.Join(res.Completed, "\n")}, err
}

func withStepSplitDirectory(opts StepOptions) StepOptions {
	if opts.Issue > 0 && opts.SplitDir == "" && opts.GitDir != "" {
		opts.SplitDir = splitDirectory(opts.GitDir, opts.Issue)
	}
	return opts
}

func commitStepCandidate(opts StepOptions, writerOutput string, checkpoint stepCheckpoint) (string, string, string, bool, error) {
	if opts.Branch == "" {
		return "", "", "", false, fmt.Errorf("publication branch is required")
	}
	if err := checkpoint(WorkCommitting, "writer complete or resuming"); err != nil {
		return "", "", "", false, fmt.Errorf("save commit state: %w", err)
	}
	base, candidate, previous, err := opts.Client.CommitCandidate(opts.Branch, subject(writerOutput, opts.Title))
	if err != nil {
		if saveErr := checkpoint(WorkCommitting, "commit failed: "+err.Error()); saveErr != nil {
			return "", "", "", false, fmt.Errorf("commit failed (%v), save work state: %w", err, saveErr)
		}
		return "", "", "", false, fmt.Errorf("commit candidate: %w", err)
	}
	if candidate == base {
		return base, candidate, previous, true, nil
	}
	if err := checkpoint(WorkChecking, "candidate committed"); err != nil {
		return "", "", "", false, fmt.Errorf("save check state: %w", err)
	}
	return base, candidate, previous, false, nil
}

func reviewCandidate(ctx context.Context, opts StepOptions, ticket StepTicket, base, candidate, previous string, checkpoint stepCheckpoint) (candidateReview, *StepResult, error) {
	reviewed := candidateReview{candidate: candidate, previous: previous, state: "failed"}
	var lastVerified judge.Verified
	for {
		inspection, err := inspectCandidate(ctx, opts, ticket, base, reviewed.candidate, checkpoint)
		if err != nil {
			return candidateReview{}, nil, err
		}
		if inspection.checkErr != nil {
			if !lastVerified.Valid() {
				return candidateReview{}, nil, inspection.checkErr
			}
			if err := opts.Client.RestoreCandidate(opts.Branch, lastVerified.Candidate()); err != nil {
				return candidateReview{}, nil, fmt.Errorf("restore last checked candidate after repair failed (%v): %w", inspection.checkErr, err)
			}
			reviewed.verified = lastVerified
			reviewed.state = "Important findings are still open"
			reviewed.reason = inspection.checkErr.Error()
			break
		}
		reviewed.verified = inspection.verified
		lastVerified = inspection.verified
		if len(inspection.important) == 0 {
			reviewed.state = inspection.state
			reviewed.reason = inspection.reason
			break
		}
		reviewed.state = "Important findings are still open"
		if reviewed.repairs >= maxReviewRepairs {
			break
		}
		repair, err := applyReviewRepair(opts, base, reviewed.candidate, reviewed.verified, inspection.important, checkpoint)
		if err != nil {
			return candidateReview{}, nil, err
		}
		if repair.question != "" {
			waiting, err := waitAfterRepairQuestion(opts, reviewed, repair.question)
			if err != nil {
				return candidateReview{}, nil, err
			}
			return candidateReview{}, waiting, nil
		}
		if repair.failed {
			reviewed.reason = repair.reason
			break
		}
		reviewed.candidate = repair.candidate
		if reviewed.previous == "" {
			reviewed.previous = repair.previous
		}
		reviewed.repairs++
	}
	return reviewed, nil, nil
}

func waitAfterRepairQuestion(opts StepOptions, reviewed candidateReview, question string) (*StepResult, error) {
	if err := postOwnerQuestion(opts.Client, opts.Issue, opts.PRNumber, question); err != nil {
		return nil, fmt.Errorf("post owner question: %w", err)
	}
	if err := opts.Client.RestoreCandidate(opts.Branch, reviewed.verified.Candidate()); err != nil {
		return nil, fmt.Errorf("restore checked candidate after owner question: %w", err)
	}
	waiting := StepResult{Action: "waiting", ReviewState: reviewed.state, Repairs: reviewed.repairs}
	return &waiting, nil
}

func inspectCandidate(ctx context.Context, opts StepOptions, ticket StepTicket, base, candidate string, checkpoint stepCheckpoint) (candidateInspection, error) {
	checked, checkErr := judge.Check(ctx, judge.Options{
		Base: base, Candidate: candidate, Checks: opts.Checks, StrictPath: opts.StrictPaths,
	}, opts.Client)
	outcome := "checks passed"
	if checkErr != nil {
		outcome = "checks failed: " + checkErr.Error()
	}
	if err := checkpoint(WorkChecking, outcome); err != nil {
		return candidateInspection{}, fmt.Errorf("save check outcome: %w", err)
	}
	if checkErr != nil {
		return candidateInspection{checkErr: checkErr}, nil
	}
	inspection := candidateInspection{verified: checked}
	if opts.ReviewPrompt == "" {
		inspection.state = "disabled"
		return inspection, nil
	}
	diff, err := opts.Client.Diff(base, candidate)
	if err != nil {
		return candidateInspection{}, fmt.Errorf("read candidate diff: %w", err)
	}
	reviewPrompt := withTicket(opts.ReviewPrompt, ticket) + "\n\nReturn exactly one JSON object with this shape: {\"findings\":[{\"severity\":\"important|nit|pre-existing\",\"path\":\"optional\",\"line\":0,\"message\":\"required\"}]}. Use an empty findings array for a clean review. Do not return prose outside JSON.\n\nChange:\n" + diff
	review := opts.Runner.RunReviewer(reviewPrompt)
	if err := checkpoint(WorkReviewing, runOutcome(review)); err != nil {
		return candidateInspection{}, fmt.Errorf("save review outcome: %w", err)
	}
	if review.ExitCode != 0 {
		inspection.state = "failed"
		inspection.reason = strings.TrimSpace(review.Stderr)
		if inspection.reason == "" {
			inspection.reason = fmt.Sprintf("reviewer exited %d", review.ExitCode)
		}
		return inspection, nil
	}
	verdict, err := runner.ParseReviewVerdict([]byte(review.Stdout))
	if err != nil {
		inspection.state = "failed"
		inspection.reason = "review failed: " + err.Error()
		return inspection, nil
	}
	inspection.important = importantFindings(verdict)
	if len(inspection.important) == 0 {
		inspection.state = "clean"
	}
	return inspection, nil
}

func applyReviewRepair(opts StepOptions, base, candidate string, verified judge.Verified, important []runner.ReviewFinding, checkpoint stepCheckpoint) (repairAttempt, error) {
	repairJSON, err := json.Marshal(important)
	if err != nil {
		return repairAttempt{}, err
	}
	fixed := opts.Runner.RunWriter("Repair only these Important findings, preserve all protected paths, and run no skipped checks.\n" + string(repairJSON))
	if err := checkpoint(WorkWriting, runOutcome(fixed)); err != nil {
		return repairAttempt{}, fmt.Errorf("save repair outcome: %w", err)
	}
	if fixed.ExitCode != 0 {
		if err := opts.Client.RestoreCandidate(opts.Branch, candidate); err != nil {
			return repairAttempt{}, fmt.Errorf("restore checked candidate after repair failure: %w", err)
		}
		reason := fmt.Sprintf("repair failed (%d): %s", fixed.ExitCode, strings.TrimSpace(fixed.Stderr))
		return repairAttempt{failed: true, reason: reason}, nil
	}
	if question := ownerQuestion(fixed.Stdout); question != "" {
		return repairAttempt{question: question}, nil
	}
	nextBase, nextCandidate, nextPrevious, err := opts.Client.CommitCandidate(opts.Branch, subject(fixed.Stdout, opts.Title))
	if err != nil {
		if restoreErr := opts.Client.RestoreCandidate(opts.Branch, verified.Candidate()); restoreErr != nil {
			return repairAttempt{}, fmt.Errorf("commit repair failed (%v), restore failed: %w", err, restoreErr)
		}
		return repairAttempt{failed: true, reason: err.Error()}, nil
	}
	if nextBase != base {
		if err := opts.Client.RestoreCandidate(opts.Branch, verified.Candidate()); err != nil {
			return repairAttempt{}, fmt.Errorf("repair changed base from %s to %s, restore failed: %w", base, nextBase, err)
		}
		reason := fmt.Sprintf("repair changed base from %s to %s", base, nextBase)
		return repairAttempt{failed: true, reason: reason}, nil
	}
	return repairAttempt{candidate: nextCandidate, previous: nextPrevious}, nil
}

func publishCandidate(opts StepOptions, lock *publication.TicketLock, reviewed candidateReview, checkpoint stepCheckpoint) (StepResult, error) {
	body := reviewBody(opts.Body, reviewed.state, reviewed.reason, reviewed.repairs)
	if err := checkpoint(WorkPublishing, "candidate reviewed"); err != nil {
		return StepResult{}, fmt.Errorf("save publish state: %w", err)
	}
	pubOpts := opts.Publish
	pubOpts.Lock = lock
	pubOpts.Branch = opts.Branch
	pubOpts.Title = opts.Title
	pubOpts.Body = body
	pubOpts.Previous = reviewed.previous
	pubOpts.StrictPaths = opts.StrictPaths
	pubOpts.Client = opts.Client
	published, err := publish.Draft(pubOpts, reviewed.verified)
	if err != nil {
		if saveErr := checkpoint(WorkPublishing, "publication failed: "+err.Error()); saveErr != nil {
			return StepResult{}, fmt.Errorf("publish failed (%v), save work state: %w", err, saveErr)
		}
		return StepResult{Action: "publish", ReviewState: reviewed.state, Repairs: reviewed.repairs, Body: body}, err
	}
	if err := checkpoint(WorkPublishing, "published"); err != nil {
		return StepResult{}, fmt.Errorf("save published state: %w", err)
	}
	return StepResult{Action: "published", ReviewState: reviewed.state, Repairs: reviewed.repairs, PRNumber: published.PRNumber, Body: body}, nil
}


func runOutcome(result runner.RunResult) string {
	if result.OutOfTime {
		return "budget exhausted"
	}
	switch result.ExitCode {
	case 130:
		return "interrupted by SIGINT"
	case 143:
		return "interrupted by SIGTERM"
	case 0:
		return "completed"
	default:
		return fmt.Sprintf("agent exited %d", result.ExitCode)
	}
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
		b.WriteString("\nRepairs kept: " + fmt.Sprint(repairs))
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
