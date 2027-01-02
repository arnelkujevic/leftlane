package upkeep

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/judge"
	"github.com/arnelkujevic/leftlane/internal/publication"
	"github.com/arnelkujevic/leftlane/internal/runner"
)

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
		if done {
			return early, err
		}
		if err != nil {
			return StepResult{}, err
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

func verificationEvidence(body string, verified judge.Verified) string {
	checks := verified.Checks()
	warnings := verified.PathWarnings()
	if len(checks) == 0 && len(warnings) == 0 {
		return body
	}
	var evidence strings.Builder
	evidence.WriteString(body)
	evidence.WriteString("\n\n## Verification\n")
	if len(checks) > 0 {
		evidence.WriteString("\nChecks passed:\n")
		for _, check := range checks {
			evidence.WriteString("- " + check.Name + "\n")
		}
	}
	if len(warnings) > 0 {
		evidence.WriteString("\nProtected path warnings:\n")
		for _, warning := range warnings {
			evidence.WriteString("- " + warning + "\n")
		}
	}
	return evidence.String()
}
