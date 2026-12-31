package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/arnelkujevic/leftlane/internal/judge"
	"github.com/arnelkujevic/leftlane/internal/proc"
	"github.com/arnelkujevic/leftlane/internal/publication"
	"github.com/arnelkujevic/leftlane/internal/publish"
	"github.com/arnelkujevic/leftlane/internal/runner"
	"github.com/arnelkujevic/leftlane/internal/ticket"
)

var secretTicketPath = regexp.MustCompile(`(?i)(^|/)\.env(\..*)?$|\.env$|(^|/)(credentials|secrets)\.json$|\.(pem|key|p12|pfx)$|(^|/)id_(rsa|ed25519)(\.pub)?$`)
var sampleSecretPath = regexp.MustCompile(`(?i)\.example$|(^|[/._-])(example|sample|template)\.env$`)

type ticketRemote struct {
	repo, gitDir, checkDir string
	issue                  int
	body                   []byte
	stdout                 io.Writer
	started                time.Time
}

func (r *ticketRemote) call(args ...string) ([]byte, error) {
	return ticketCommand(context.Background(), r.repo, os.Environ(), "gh", args...)
}

func (*ticketRemote) ListOpenIssues(string, int) ([]int, error) { return nil, nil }

func (r *ticketRemote) GetIssueStatus(issue int) (string, string, error) {
	b, err := r.call("issue", "view", strconv.Itoa(issue), "--json", "state,author", "--jq", ".state + \" \" + .author.login")
	if err != nil {
		return "", "", err
	}
	var state, author string
	_, err = fmt.Sscan(string(b), &state, &author)
	return state, author, err
}

func (r *ticketRemote) HasOpenPR(branch string) (bool, error) {
	b, err := r.call("pr", "list", "--head", branch, "--state", "open", "--json", "number", "--jq", ".[].number")
	return len(bytes.TrimSpace(b)) > 0, err
}

func (r *ticketRemote) ListOwnerCommentsJSONL(issue int, owner string) ([]byte, error) {
	return r.call("issue", "view", strconv.Itoa(issue), "--json", "comments", "--jq", ".comments[] | select(.author.login == \""+owner+"\") | .body | @json")
}

func (r *ticketRemote) GetDependencies(issue int) (int, int, error) {
	b, err := r.call("api", fmt.Sprintf("repos/{owner}/{repo}/issues/%d", issue), "--jq", "[.sub_issues_summary.total // 0, .issue_dependencies_summary.blocked_by // 0] | join(\" \")")
	if err != nil {
		return 0, 0, err
	}
	var sub, blocked int
	_, err = fmt.Sscan(string(b), &sub, &blocked)
	return sub, blocked, err
}

func runUpkeepTicket(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintln(stderr, "usage: leftlane upkeep ticket N")
		return 2
	}
	requested, err := strconv.Atoi(args[0])
	if err != nil || requested <= 0 {
		_, _ = fmt.Fprintln(stderr, "upkeep ticket: N must be a positive issue number")
		return 2
	}
	return runUpkeepTicketNumber(requested, stdout, stderr)
}

func runUpkeepTicketNumber(requested int, stdout, stderr io.Writer) int {
	root, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "upkeep ticket: %v\n", err)
		return 1
	}
	repo := strings.TrimSpace(string(root))
	gitDirOut, err := gitOutput(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "upkeep ticket: %v\n", err)
		return 1
	}
	gitDir := strings.TrimSpace(string(gitDirOut))
	rt := &ticketRemote{repo: repo, gitDir: gitDir, stdout: stdout, started: time.Now()}
	ownerRaw, err := rt.call("api", "user", "--jq", ".login")
	if err != nil || strings.TrimSpace(string(ownerRaw)) == "" {
		_, _ = fmt.Fprintf(stderr, "upkeep ticket: cannot read GitHub login: %v\n", err)
		return 1
	}
	owner := strings.TrimSpace(string(ownerRaw))
	state := ticketStart
	if err := advanceTicket(&state, ticketBegin, effectSelect); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	sel, err := rt.selectTicket(owner, requested, gitDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "upkeep ticket: select: %v\n", err)
		return 1
	}
	if sel.Number == 0 {
		_, _ = fmt.Fprintln(stderr, sel.Reason)
		return 1
	}
	if err := advanceTicket(&state, ticketSelected, effectWrite); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if err := rt.run(sel, &state); err != nil {
		_, _ = fmt.Fprintf(stderr, "upkeep ticket #%d: %v\n", sel.Number, err)
		return 1
	}
	return 0
}

func (r *ticketRemote) selectTicket(owner string, requested int, gitDir string) (ticket.SelectResult, error) {
	return ticket.Select(ticket.SelectOptions{Owner: owner, Requested: requested, GitDir: gitDir, Client: r})
}

func advanceTicket(state *ticketState, event ticketEvent, effect ticketEffect) error {
	next, effects, ok := step(*state, event)
	if !ok || (effect == ticketEffect(255) && len(effects) != 0) || (effect != ticketEffect(255) && (len(effects) != 1 || effects[0] != effect)) {
		return fmt.Errorf("invalid ticket transition %d/%d", *state, event)
	}
	*state = next
	return nil
}

type ticketAttempt struct {
	title, base, work string
	answer            runner.RunResult
	checks            []string
}

func (r *ticketRemote) run(sel ticket.SelectResult, state *ticketState) error {
	r.issue = sel.Number
	a, err := r.prepare(sel)
	if err != nil {
		return err
	}
	defer r.removeWorktree(a.work)
	candidate, changed, err := r.commit(a, state)
	if err != nil || !changed {
		return err
	}
	verified, err := r.verify(a, candidate, state)
	if err != nil {
		return err
	}
	return r.publish(a, verified, state)
}

func (r *ticketRemote) prepare(sel ticket.SelectResult) (*ticketAttempt, error) {
	titleRaw, err := r.call("issue", "view", strconv.Itoa(r.issue), "--json", "title", "--jq", ".title")
	if err != nil {
		return nil, err
	}
	body, err := r.call("issue", "view", strconv.Itoa(r.issue), "--json", "body", "--jq", ".body")
	if err != nil {
		return nil, err
	}
	r.body = body
	fitBody, err := ticket.FitIssueBody(body, 16000, r.issue)
	if err != nil {
		return nil, err
	}
	comments, err := ticket.PackComments(sel.CommentsJSON, 16000, r.issue, "writer")
	if err != nil {
		return nil, err
	}
	baseRef, err := r.baseRef()
	if err != nil {
		return nil, err
	}
	baseRaw, err := gitOutput(r.repo, "rev-parse", baseRef)
	if err != nil {
		return nil, err
	}
	a := &ticketAttempt{title: strings.TrimSpace(string(titleRaw)), base: strings.TrimSpace(string(baseRaw))}
	a.work, err = os.MkdirTemp("", "leftlane-ticket-")
	if err != nil {
		return nil, err
	}
	if _, err := gitOutput(r.repo, "worktree", "add", "-q", "--detach", a.work, a.base); err != nil {
		r.removeWorktree(a.work)
		return nil, err
	}
	promptTemplate, err := os.ReadFile(filepath.Join(a.work, ".agents", "ticket.md"))
	if err != nil {
		r.removeWorktree(a.work)
		return nil, err
	}
	agent, err := makeTicketRunner(a.work)
	if err != nil {
		r.removeWorktree(a.work)
		return nil, err
	}
	a.answer = agent.RunWriter(fmt.Sprintf("%s\n\n# %s\n\n%s\n\n%s", promptTemplate, a.title, fitBody, comments))
	if a.answer.ExitCode != 0 {
		r.removeWorktree(a.work)
		return nil, fmt.Errorf("writer failed (%d): %s", a.answer.ExitCode, strings.TrimSpace(a.answer.Stderr))
	}
	return a, nil
}

func (r *ticketRemote) commit(a *ticketAttempt, state *ticketState) (string, bool, error) {
	if _, err := gitOutput(a.work, "add", "-A"); err != nil {
		return "", false, err
	}
	paths, err := gitOutput(a.work, "diff", "--cached", "--no-renames", "--diff-filter=d", "--name-only", "-z", a.base)
	if err != nil {
		return "", false, err
	}
	bad := secretPaths(paths)
	if len(bad) > 0 {
		return "", false, fmt.Errorf("refused secret-named file: %s", strings.Join(bad, " "))
	}
	changed, err := gitHasStagedChanges(a.work)
	if err != nil {
		return "", false, err
	}
	if !changed {
		if err := advanceTicket(state, ticketAnswer, effectCommit); err != nil {
			return "", false, err
		}
		if err := advanceTicket(state, ticketNoChanges, ticketEffect(255)); err != nil {
			return "", false, err
		}
		_, _ = fmt.Fprintln(r.stdout, "nothing to do")
		return "", false, nil
	}
	if err := advanceTicket(state, ticketAnswer, effectCommit); err != nil {
		return "", false, err
	}
	if _, err := gitOutput(a.work, "commit", "-q", "--no-verify", "-m", subject(a.title, "ticket")); err != nil {
		return "", false, err
	}
	candidate, err := gitOutput(a.work, "rev-parse", "HEAD")
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(string(candidate)), true, nil
}

func secretPaths(paths []byte) []string {
	var bad []string
	for _, p := range ticket.ParseNULPaths(paths) {
		if secretTicketPath.MatchString(p) && !sampleSecretPath.MatchString(p) {
			bad = append(bad, p)
		}
	}
	return bad
}

func (r *ticketRemote) verify(a *ticketAttempt, candidate string, state *ticketState) (judge.Verified, error) {
	if err := advanceTicket(state, ticketCommitted, effectJudge); err != nil {
		return judge.Verified{}, err
	}
	r.checkDir = a.work
	checks := []string{"scripts/check.sh"}
	if _, err := gitOutput(r.repo, "cat-file", "-e", a.base+":scripts/try.sh"); err == nil {
		checks = append(checks, "scripts/try.sh")
	}
	a.checks = checks
	verified, err := judge.Check(context.Background(), judge.Options{Base: a.base, Candidate: candidate, Checks: checks}, r)
	if err != nil {
		return judge.Verified{}, err
	}
	if err := advanceTicket(state, ticketVerified, effectPublish); err != nil {
		return judge.Verified{}, err
	}
	return verified, nil
}

func (r *ticketRemote) publish(a *ticketAttempt, verified judge.Verified, state *ticketState) error {
	branch := fmt.Sprintf("ticket/%d", r.issue)
	previous, err := r.RemoteTip(branch)
	if err != nil {
		return err
	}
	if previous == "" {
		previous = "-"
	}
	checks := strings.Join(a.checks, " and ")
	body := fmt.Sprintf("An agent wrote this change. Green before it was pushed: %s.\n- Verified revision: %s\n- Base: %s\n- Checks: %s\n\n---\n\n%s\n\nCloses #%d\n", checks, verified.Candidate(), verified.Base(), checks, a.answer.Stdout, r.issue)
	if warnings := verified.PathWarnings(); len(warnings) > 0 {
		body += fmt.Sprintf("\nIt changes what decides what passes, read this first: %s\n", strings.Join(warnings, " "))
	}
	pubLock := filepath.Join(r.gitDir, fmt.Sprintf("upkeep-publish-ticket-%d", r.issue))
	_, err = publish.Draft(publication.PublishOptions{LockPath: pubLock, GuardPath: filepath.Join(r.gitDir, "upkeep-pid-guard"), PendingPath: filepath.Join(r.gitDir, fmt.Sprintf("upkeep-draft-%d", r.issue)), SelfPID: os.Getpid(), Branch: branch, Title: a.title, Body: body, Previous: previous, Client: r}, verified)
	if err != nil {
		return err
	}
	if err := advanceTicket(state, ticketPublished, ticketEffect(255)); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(r.stdout, "draft pull request: %s\n", branch)
	return runner.RecordReceipt(filepath.Join(r.gitDir, "upkeep-runs.tsv"), runner.Receipt{UTC: r.started, Job: "ticket", Number: strconv.Itoa(r.issue), Outcome: "opened", Seconds: int64(time.Since(r.started).Seconds())})
}

func (r *ticketRemote) removeWorktree(work string) {
	_, _ = gitOutput(r.repo, "worktree", "remove", "--force", work)
	_ = os.RemoveAll(work)
}

func makeTicketRunner(work string) (*runner.Runner, error) {
	budget, err := runner.ParseBudget(os.Getenv("AGENT_BUDGET_SECONDS"))
	if err != nil {
		return nil, err
	}
	each := runner.DefaultEachSeconds
	if raw := os.Getenv("LIMIT"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("LIMIT must be positive seconds")
		}
		each = n
	}
	_, reviewSet := os.LookupEnv("REVIEW_AGENT")
	return &runner.Runner{BudgetSeconds: budget, EachSeconds: each, WriterCmd: os.Getenv("AGENT"), ReviewCmd: os.Getenv("REVIEW_AGENT"), ReviewSet: reviewSet, ReviewIsolation: os.Getenv("REVIEW_ISOLATION"), Dir: work}, nil
}

func (r *ticketRemote) baseRef() (string, error) {
	if _, err := gitOutput(r.repo, "fetch", "-q", "origin"); err != nil {
		return "", err
	}
	if b, err := gitOutput(r.repo, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && strings.TrimSpace(string(b)) != "" {
		return strings.TrimSpace(string(b)), nil
	}
	for _, ref := range []string{"origin/main", "origin/master"} {
		if _, err := gitOutput(r.repo, "rev-parse", "--verify", ref); err == nil {
			return ref, nil
		}
	}
	return "", fmt.Errorf("cannot find origin default branch")
}

func gitHasStagedChanges(dir string) (bool, error) {
	cmd := proc.Command("git", "diff", "--cached", "--quiet")
	cmd.Dir = dir
	err := cmd.Run()
	if err == nil {
		return false, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return true, nil
	}
	return false, err
}

func gitOutput(dir string, args ...string) ([]byte, error) {
	return ticketCommand(context.Background(), dir, os.Environ(), "git", args...)
}

func ticketCommand(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %s: %w", name, strings.Join(args, " "), strings.TrimSpace(string(out)), err)
	}
	return out, nil
}

func cleanTicketCheckEnv(env []string) []string {
	blocked := map[string]bool{"AGENT": true, "REVIEW_AGENT": true, "REVIEW_ISOLATION": true, "DRY": true, "LIMIT": true, "CHECK_LIMIT": true, "AGENT_BUDGET_SECONDS": true, "TESTS": true}
	clean := make([]string, 0, len(env))
	for _, value := range env {
		key, _, _ := strings.Cut(value, "=")
		if !blocked[key] {
			clean = append(clean, value)
		}
	}
	return clean
}
