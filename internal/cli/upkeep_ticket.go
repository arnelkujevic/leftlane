package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/limit"
	"github.com/arnelkujevic/leftlane/internal/proc"
	"github.com/arnelkujevic/leftlane/internal/publication"
	"github.com/arnelkujevic/leftlane/internal/runner"
	"github.com/arnelkujevic/leftlane/internal/ticket"
	"github.com/arnelkujevic/leftlane/internal/upkeep"
)

func runUpkeepTicket(args []string, out, errOut io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintln(errOut, "usage: leftlane upkeep ticket ISSUE")
		return 2
	}
	issue, err := strconv.Atoi(args[0])
	if err != nil || issue <= 0 {
		_, _ = fmt.Fprintln(errOut, "upkeep ticket: ISSUE must be a positive number")
		return 2
	}
	return runUpkeepStep("ticket", issue, out, errOut)
}
func runUpkeepCleanup(args []string, out, errOut io.Writer) int {
	if len(args) != 0 {
		_, _ = fmt.Fprintln(errOut, "usage: leftlane upkeep cleanup")
		return 2
	}
	return runUpkeepStep("cleanup", 0, out, errOut)
}

func stepDirectories() (string, string, error) {
	root, err := stepGit(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", err
	}
	repo := strings.TrimSpace(string(root))
	common, err := stepGit(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", "", err
	}
	return repo, strings.TrimSpace(string(common)), nil
}

func runUpkeepStep(job string, issue int, out, errOut io.Writer) int {
	repo, gitDir, err := stepDirectories()
	if err != nil {
		return stepFailure(errOut, 1, "upkeep "+job, err)
	}
	branch, name, promptName, title := stepNames(issue)
	lockPath := filepath.Join(gitDir, "upkeep-run.lock")
	lock, err := publication.AcquireTicketLock(lockPath)
	if err != nil {
		return stepFailure(errOut, 1, "upkeep "+job, err)
	}
	defer func() { _ = lock.Close() }()
	statePath := upkeep.WorkStatePathFor(repo, job, issue)
	base, err := prepareStepBranch(repo, statePath, branch, job, issue)
	if err != nil {
		return stepFailure(errOut, 1, "upkeep "+job+": prepare working copy", err)
	}
	client := &upkeepCommandClient{worktree: repo, base: base, branch: branch}
	if issue > 0 {
		number, err := client.publishedTicket(statePath)
		if err != nil {
			return stepFailure(errOut, 1, "reconcile ticket draft", err)
		}
		if number > 0 {
			_, _ = fmt.Fprintf(out, "published #%d\n", number)
			return 0
		}
	}
	prompt, review, err := stepPrompts(repo, promptName)
	if err != nil {
		return stepFailure(errOut, 1, "upkeep "+job+": read prompt", err)
	}
	agent, err := stepRunnerFromEnv(repo)
	if err != nil {
		return stepFailure(errOut, 2, "upkeep budget", err)
	}
	checks := []string{"scripts/check.sh"}
	if _, err := os.Stat(filepath.Join(repo, "scripts", "try.sh")); err == nil {
		checks = append(checks, "scripts/try.sh")
	}
	result, err := upkeep.RunStep(context.Background(), upkeep.StepOptions{
		Job: job, Issue: issue, Branch: branch, Title: title, Prompt: string(prompt),
		ReviewPrompt: string(review), Checks: checks, StrictPaths: true, GitDir: gitDir,
		WorktreeBase: base, Runner: agent, Client: client,
		Lock: lock,
		Publish: publication.PublishOptions{
			LockPath:    lockPath,
			PendingPath: filepath.Join(gitDir, "upkeep-draft-"+name),
		},
	})
	if err != nil {
		return stepFailure(errOut, 1, "upkeep "+job, err)
	}
	_, _ = fmt.Fprintf(out, "upkeep %s: %s", job, result.Action)
	if result.PRNumber > 0 {
		_, _ = fmt.Fprintf(out, " #%d", result.PRNumber)
	}
	_, _ = fmt.Fprintln(out)
	return 0
}

func stepNames(issue int) (branch, name, promptName, title string) {
	branch, name, promptName, title = "upkeep/cleanup", "cleanup", "cleanup.md", "Cleanup"
	if issue > 0 {
		branch, name, promptName, title = fmt.Sprintf("ticket/%d", issue), fmt.Sprintf("ticket-%d", issue), "ticket.md", fmt.Sprintf("Ticket #%d", issue)
	}
	return
}

func stepPrompts(repo, promptName string) (string, string, error) {
	prompt, err := os.ReadFile(filepath.Join(repo, ".agents", promptName))
	if err != nil {
		return "", "", err
	}
	review, _ := os.ReadFile(filepath.Join(repo, ".agents", "review.md"))
	return string(prompt), string(review), nil
}

func stepRunnerFromEnv(repo string) (*runner.Runner, error) {
	budget, err := runner.ParseBudget(os.Getenv("AGENT_BUDGET_SECONDS"))
	if err != nil {
		return nil, err
	}
	each := runner.DefaultEachSeconds
	if raw := os.Getenv("LIMIT"); raw != "" {
		each, err = limit.ParseSeconds(raw)
		if err != nil {
			return nil, err
		}
	}
	if budget == 0 {
		budget = each
	}
	_, reviewSet := os.LookupEnv("REVIEW_AGENT")
	return &runner.Runner{BudgetSeconds: budget, EachSeconds: each, WriterCmd: os.Getenv("AGENT"), ReviewCmd: os.Getenv("REVIEW_AGENT"), ReviewSet: reviewSet, ReviewIsolation: os.Getenv("REVIEW_ISOLATION"), Dir: repo}, nil
}

func prepareStepBranch(repo, statePath, branch, job string, issue int) (string, error) {
	state, stateErr := upkeep.LoadWorkStateAt(repo, statePath)
	if stateErr == nil {
		if state.Job != job || state.Ticket != issue {
			return "", fmt.Errorf("saved state belongs to another job")
		}
		current, err := stepGit(repo, "branch", "--show-current")
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(string(current)) != branch {
			return "", fmt.Errorf("resume on saved branch %s", branch)
		}
		return state.Base, nil
	}
	if !os.IsNotExist(stateErr) {
		return "", stateErr
	}
	status, err := stepGit(repo, "status", "--porcelain=v1", "-z")
	if err != nil {
		return "", err
	}
	if len(status) != 0 {
		return "", fmt.Errorf("worktree must be clean before starting a new job")
	}
	if _, err := stepGit(repo, "switch", branch); err != nil {
		if _, err = stepGit(repo, "switch", "-c", branch); err != nil {
			return "", err
		}
	}
	base, err := stepGit(repo, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	baseSHA := strings.TrimSpace(string(base))
	if err := upkeep.SaveWorkStateAt(repo, statePath, upkeep.WorkState{Job: job, Ticket: issue, Base: baseSHA, Phase: upkeep.WorkWriting}); err != nil {
		return "", err
	}
	return baseSHA, nil
}

type upkeepCommandClient struct {
	worktree, base, branch string
	body                   []byte
}

func (c *upkeepCommandClient) publishedTicket(statePath string) (int, error) {
	state, err := upkeep.LoadWorkStateAt(c.worktree, statePath)
	if err != nil || state.Phase != upkeep.WorkPublishing || state.Outcome != "published" {
		return 0, err
	}
	head, err := stepGit(c.worktree, "rev-parse", "HEAD")
	if err != nil {
		return 0, err
	}
	history, err := c.ListDraftHistory(c.branch)
	if err != nil {
		return 0, err
	}
	existing, err := publication.ReconcileDraftHistory(history, c.branch, strings.TrimSpace(string(head)))
	if err != nil || existing.Outcome != publication.ReconcilePublished {
		return 0, err
	}
	return existing.PRNumber, nil
}

func (c *upkeepCommandClient) LoadTicket(number int) (upkeep.StepTicket, error) {
	out, err := stepCommand(c.worktree, "gh", "issue", "view", strconv.Itoa(number), "--json", "title,body")
	if err != nil {
		return upkeep.StepTicket{}, err
	}
	var t upkeep.StepTicket
	if err := json.Unmarshal(out, &t); err != nil {
		return t, err
	}
	t.Number = number
	c.body = []byte(t.Body)
	return t, nil
}

var secretTicketPath = regexp.MustCompile(`(?i)(^|/)\.env(\..*)?$|\.env$|(^|/)(credentials|secrets)\.json$|\.(pem|key|p12|pfx)$|(^|/)id_(rsa|ed25519)(\.pub)?$`)
var sampleSecretPath = regexp.MustCompile(`(?i)\.example$|(^|[/._-])(example|sample|template)\.env$`)

func (c *upkeepCommandClient) CommitCandidate(_ string, subject string) (string, string, string, error) {
	status, err := stepCommand(c.worktree, "git", "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return "", "", "", err
	}
	if len(status) > 0 {
		if _, err := stepCommand(c.worktree, "git", "add", "-A"); err != nil {
			return "", "", "", err
		}
	}
	paths, err := stepGit(c.worktree, "diff", "--cached", "--no-renames", "--diff-filter=d", "--name-only", "-z", c.base)
	if err != nil {
		return "", "", "", err
	}
	for _, path := range ticket.ParseNULPaths(paths) {
		if secretTicketPath.MatchString(path) && !sampleSecretPath.MatchString(path) {
			return "", "", "", fmt.Errorf("refused secret-named file: %s", path)
		}
	}
	if len(status) > 0 {
		if _, err := stepCommand(c.worktree, "git", "commit", "-q", "-m", subject); err != nil {
			return "", "", "", err
		}
	}
	candidate, err := stepCommand(c.worktree, "git", "rev-parse", "HEAD")
	if err != nil {
		return "", "", "", err
	}
	previous, err := c.RemoteTip(c.branch)
	if previous == "" {
		previous = "-"
	}
	return c.base, strings.TrimSpace(string(candidate)), previous, err
}

func (c *upkeepCommandClient) RestoreCandidate(_ string, revision string) error {
	_, err := stepCommand(c.worktree, "git", "reset", "--mixed", revision)
	return err
}
func (c *upkeepCommandClient) Diff(base, candidate string) (string, error) {
	out, err := stepCommand(c.worktree, "git", "diff", base, candidate)
	return string(out), err
}
func (c *upkeepCommandClient) PostQuestion(issue, pr int, question string) error {
	kind, number := "issue", issue
	if pr > 0 {
		kind, number = "pr", pr
	} else if issue <= 0 {
		return fmt.Errorf("owner question has no ticket")
	}
	_, err := stepCommand(c.worktree, "gh", kind, "comment", strconv.Itoa(number), "--body", question)
	return err
}

func (c *upkeepCommandClient) IsAncestor(base, candidate string) bool {
	_, err := stepCommand(c.worktree, "git", "merge-base", "--is-ancestor", base, candidate)
	return err == nil
}

func (c *upkeepCommandClient) CheckProtectedPaths(base, candidate string) ([]string, error) {
	data, err := stepCommand(c.worktree, "git", "diff", "--name-only", "-z", base, candidate)
	if err != nil {
		return nil, err
	}
	return ticket.MatchProtectedPaths(c.body, ticket.ParseNULPaths(data))
}

func (c *upkeepCommandClient) RunCheck(ctx context.Context, check string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 130, err
	}
	return limit.Run(3600, []string{"sh", "-c", check}, limit.Options{Dir: c.worktree, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Env: os.Environ()}), nil
}

func (c *upkeepCommandClient) RemoteTip(branch string) (string, error) {
	out, err := stepCommand(c.worktree, "git", "ls-remote", "--heads", "origin", "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return "", nil
	}
	return fields[0], nil
}
func (c *upkeepCommandClient) ListDraftHistory(branch string) ([]byte, error) {
	return stepCommand(c.worktree, "gh", "api", "repos/{owner}/{repo}/pulls?state=all&head={owner}:"+branch+"&per_page=100", "--paginate")
}

func (c *upkeepCommandClient) PushBranch(branch, previous, revision string) error {
	if previous != "" && !c.IsAncestor(previous, revision) {
		return fmt.Errorf("candidate does not descend from current remote tip")
	}
	_, err := stepCommand(c.worktree, "git", "push", "--force-with-lease=refs/heads/"+branch+":"+previous, "origin", revision+":refs/heads/"+branch)
	return err
}

func (c *upkeepCommandClient) CreateDraft(branch, title, body string) (int, error) {
	out, err := stepCommand(c.worktree, "gh", "pr", "create", "--draft", "--head", branch, "--title", title, "--body", body)
	if err != nil {
		return 0, err
	}
	url := strings.TrimSpace(string(out))
	i := strings.LastIndex(url, "/pull/")
	if i < 0 {
		return 0, fmt.Errorf("gh pr create returned no pull request number")
	}
	return strconv.Atoi(url[i+len("/pull/"):])
}

func stepGit(dir string, args ...string) ([]byte, error) {
	return stepCommand(dir, "git", args...)
}

func stepCommand(dir, name string, args ...string) ([]byte, error) {
	cmd := proc.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %s: %w", name, strings.Join(args, " "), strings.TrimSpace(string(out)), err)
	}
	return out, nil
}

func stepFailure(w io.Writer, code int, prefix string, err error) int {
	_, _ = fmt.Fprintf(w, "%s: %v\n", prefix, err)
	return code
}
