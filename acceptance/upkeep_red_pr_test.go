package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestUpkeepRepairsOwnedRedPullRequestOnItsBranch(t *testing.T) {
	f := newRedUpkeepFixture(t, 0)
	out, err := runUpkeepJob(f, "ticket", `echo repaired >fee; echo "Fixed the red check"`)
	if err != nil {
		log, _ := os.ReadFile(filepath.Join(f.hub, "red-pr-log"))
		t.Fatalf("red pull request repair exited %d: %s gh=%s", shellStatus(err), out, log)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatalf("red pull request did not use one repair writer: %s", out)
	}
	prompt, readErr := os.ReadFile(filepath.Join(f.hub, "prompt"))
	if readErr != nil || !strings.Contains(string(prompt), "The red one") || !strings.Contains(string(prompt), "check failed in CI") {
		t.Fatalf("repair prompt omitted PR context or failing check: %q err=%v", prompt, readErr)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.remote, "show", "upkeep/cleanup:fee"))); got != "repaired" {
		t.Fatalf("repair did not reach the existing PR branch: %q", got)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.remote, "log", "-1", "--format=%s", "upkeep/cleanup"))); !strings.HasPrefix(got, "Repair the red check:") {
		t.Fatalf("repair commit lacks its red-check prefix: %q", got)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.project, "branch", "--show-current"))); got != "main" {
		t.Fatalf("repair changed the operator checkout to %q", got)
	}
}

func TestUpkeepDoesNotRepairRedPullRequestWhenMainIsRed(t *testing.T) {
	f := newRedUpkeepFixture(t, 0)
	writeFile(t, f.hub, "main-check", "failure", 0o644)
	out, err := runUpkeepJob(f, "ticket", `echo should-not-run >fee`)
	if shellStatus(err) != 1 || !strings.Contains(string(out), "is red on GitHub") {
		t.Fatalf("red main did not stop repair: exit=%d output=%s", shellStatus(err), out)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 || !remoteBranchExists(f, "upkeep/cleanup") {
		t.Fatal("red main started repair or removed the existing PR branch")
	}
}

func TestUpkeepStopsAutomatedRedPullRequestRepairAfterThreeCommits(t *testing.T) {
	f := newRedUpkeepFixture(t, 3)
	out, err := runUpkeepJob(f, "ticket", `echo should-not-run >fee`)
	if err != nil || !strings.Contains(string(out), "still red after three repairs") {
		t.Fatalf("three red repairs did not return control to the owner: exit=%d output=%s", shellStatus(err), out)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 {
		t.Fatal("automated red PR repair started a fourth writer")
	}
}

func TestUpkeepStopsWhenRedPullRequestCommentsCannotBeRead(t *testing.T) {
	f := newRedUpkeepFixture(t, 0)
	writeFile(t, f.hub, "fail-pr-comments", "1\n", 0o644)
	out, err := runUpkeepJob(f, "ticket", `echo should-not-run >fee`)
	if shellStatus(err) != 2 || !strings.Contains(string(out), "cannot read comments on pull request #7") {
		t.Fatalf("failed PR comment read exited %d: %s", shellStatus(err), out)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 {
		t.Fatal("failed PR comment read started the writer")
	}
}

func TestUpkeepAddressesOwnerReviewOnItsPullRequestBranch(t *testing.T) {
	f := newReviewUpkeepFixture(t)
	out, err := runUpkeepJob(f, "ticket", `echo rounded >fee; echo "Rounded to cents"`)
	if err != nil {
		log, _ := os.ReadFile(filepath.Join(f.hub, "red-pr-log"))
		t.Fatalf("review comment repair exited %d: %s gh=%s", shellStatus(err), out, log)
	}
	prompt, readErr := os.ReadFile(filepath.Join(f.hub, "prompt"))
	if readErr != nil || !strings.Contains(string(prompt), "Please round to cents") || !strings.Contains(string(prompt), "my dir/fee file.sh: Use integer math") {
		t.Fatalf("writer did not receive owner review and inline comment: %q err=%v", prompt, readErr)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.remote, "show", "ticket/12:fee"))); got != "rounded" {
		t.Fatalf("review repair did not reach the PR branch: %q", got)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.remote, "log", "-1", "--format=%s", "ticket/12"))); got != "Address review comments: Rounded to cents" {
		t.Fatalf("review repair commit has wrong subject: %q", got)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("review repair opened another pull request or called the writer more than once")
	}
}

func TestUpkeepWaitsForAnswerToOwnerReviewQuestion(t *testing.T) {
	f := newReviewUpkeepFixture(t)
	out, err := runUpkeepJob(f, "ticket", `echo "Question: which amount should I use?"`)
	if err != nil {
		log, _ := os.ReadFile(filepath.Join(f.hub, "red-pr-log"))
		t.Fatalf("review question exited %d: %s gh=%s", shellStatus(err), out, log)
	}
	comment, readErr := os.ReadFile(filepath.Join(f.hub, "pr-commented"))
	if readErr != nil || !strings.HasPrefix(string(comment), "Question:") {
		t.Fatalf("review question was not posted to its PR: %q err=%v", comment, readErr)
	}
	out, err = runUpkeepJob(f, "ticket", `echo should-not-run >fee`)
	if err != nil || lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
		t.Fatalf("unanswered review question did not hold the next run: exit=%d output=%s", shellStatus(err), out)
	}
}

func newRedUpkeepFixture(t *testing.T, repairs int) *fixture {
	t.Helper()
	f := newTicketFixture(t)
	installUpkeepGHOverrides(t, f)
	gitRun(t, f.project, "checkout", "-b", "upkeep/cleanup")
	writeFile(t, f.project, "fee", "wrong\n", 0o644)
	gitRun(t, f.project, "add", "fee")
	gitRun(t, f.project, "commit", "-m", "Initial red PR")
	for i := 1; i <= repairs; i++ {
		writeFile(t, f.project, "fee", "old repair "+strconv.Itoa(i)+"\n", 0o644)
		gitRun(t, f.project, "add", "fee")
		gitRun(t, f.project, "commit", "-m", "Repair the red check: old repair")
	}
	gitRun(t, f.project, "push", "origin", "upkeep/cleanup")
	gitRun(t, f.project, "checkout", "main")
	writeFile(t, f.hub, "red-prs", "7 upkeep/cleanup red\n", 0o644)
	writeFile(t, f.hub, "pr-comment", "", 0o644)
	writeFile(t, f.hub, "pr-body", "# The red one\n\ncheck failed in CI\n", 0o644)
	writeFile(t, f.hub, "pr-checks", "check failed in CI\n", 0o644)
	installRedPRGHOverrides(t, f)
	return f
}

func newReviewUpkeepFixture(t *testing.T) *fixture {
	t.Helper()
	f := newTicketFixture(t)
	installUpkeepGHOverrides(t, f)
	gitRun(t, f.project, "checkout", "-b", "ticket/12")
	writeFile(t, f.project, "fee", "wrong\n", 0o644)
	gitRun(t, f.project, "add", "fee")
	gitRun(t, f.project, "commit", "-m", "Initial fee")
	gitRun(t, f.project, "push", "origin", "ticket/12")
	gitRun(t, f.project, "checkout", "main")
	writeFile(t, f.hub, "red-prs", "8 ticket/12 review\n", 0o644)
	writeFile(t, f.hub, "pr-comment", "", 0o644)
	writeFile(t, f.hub, "pr-body", "# Fee is wrong\n\nMake it 5\n", 0o644)
	writeFile(t, f.hub, "review-ids", "3\n", 0o644)
	writeFile(t, f.hub, "review-body", "Please round to cents\n", 0o644)
	writeFile(t, f.hub, "review-comments", "my dir/fee file.sh: Use integer math\n", 0o644)
	installRedPRGHOverrides(t, f)
	return f
}

func installRedPRGHOverrides(t *testing.T, f *fixture) {
	t.Helper()
	base := filepath.Join(f.hub, "gh-before-red-pr")
	if err := os.Rename(filepath.Join(f.binDir, "gh"), base); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.binDir, "gh", `#!/bin/sh
echo "$*" >>"$HUB/red-pr-log"
case "$1 $2" in
  "pr list")
    [ "$3" != --author ] || { cat "$HUB/red-prs"; exit 0; } ;;
  "pr view")
    case "$*" in
      *comments*) [ ! -f "$HUB/fail-pr-comments" ] || exit 2; [ ! -f "$HUB/pr-commented" ] || cat "$HUB/pr-commented"; [ -f "$HUB/pr-commented" ] || cat "$HUB/pr-comment"; exit 0 ;;
      *"title,body"*) cat "$HUB/pr-body"; exit 0 ;;
    esac ;;
  "api "*)
    case "$2" in
      *"/pulls/8/reviews?per_page=100")
        case "$*" in *".id"*) cat "$HUB/review-ids" ;; *) cat "$HUB/review-body" ;; esac
        exit 0 ;;
      *"/pulls/8/comments?per_page=100") cat "$HUB/review-comments"; exit 0 ;;
    esac ;;
  "pr checks") cat "$HUB/pr-checks"; exit 0 ;;
  "pr comment")
    while [ "$#" -gt 0 ]; do
      case "$1" in --body-file) cp "$2" "$HUB/pr-commented"; shift 2 ;; *) shift ;; esac
    done
    exit 0 ;;
esac
exec "$HUB/gh-before-red-pr" "$@"
`, 0o755)
}

func runUpkeepJob(f *fixture, job, action string) ([]byte, error) {
	return shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{"DO": action}), "upkeep", job)
}
