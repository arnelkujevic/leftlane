package upkeep

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/publication"
	"github.com/arnelkujevic/leftlane/internal/runner"
	"github.com/arnelkujevic/leftlane/internal/ticket"
)

type stepClient struct {
	loaded       []int
	issue        StepTicket
	base         string
	candidates   []string
	candidate    int
	previous     string
	changedPaths []string
	checks       []string
	questions    []string
	pushes       int
	creates      int
	createdPR    int
	childCreates int
	failOnCreate int
	childRefs    map[string]ChildRef
	subLinks     map[int64]bool
	edges        map[[2]int64]bool
}

func (c *stepClient) LoadTicket(number int) (StepTicket, error) {
	c.loaded = append(c.loaded, number)
	if c.issue.Number == 0 {
		c.issue.Number = number
	}
	return c.issue, nil
}

func (c *stepClient) CommitCandidate(string, string) (string, string, string, error) {
	if c.candidate >= len(c.candidates) {
		return "", "", "", fmt.Errorf("no candidate configured")
	}
	sha := c.candidates[c.candidate]
	c.candidate++
	return c.base, sha, c.previous, nil
}

func (c *stepClient) RestoreCandidate(string, string) error { return nil }
func (c *stepClient) Diff(string, string) (string, error)   { return "diff", nil }
func (c *stepClient) PostQuestion(issue, pr int, question string) error {
	c.questions = append(c.questions, fmt.Sprintf("issue=%d pr=%d %s", issue, pr, question))
	return nil
}
func (c *stepClient) IsAncestor(string, string) bool { return true }
func (c *stepClient) CheckProtectedPaths(_, _ string) ([]string, error) {
	return ticket.MatchProtectedPaths([]byte(c.issue.Body), c.changedPaths)
}
func (c *stepClient) RunCheck(_ context.Context, command string) (int, error) {
	c.checks = append(c.checks, command)
	return 0, nil
}
func (c *stepClient) RemoteTip(string) (string, error)        { return "", nil }
func (c *stepClient) ListDraftHistory(string) ([]byte, error) { return []byte("[]"), nil }
func (c *stepClient) PushBranch(string, string, string) error {
	c.pushes++
	return nil
}
func (c *stepClient) CreateDraft(string, string, string) (int, error) {
	c.creates++
	return c.createdPR, nil
}
func (c *stepClient) CreateChildIssue(title, _ string) (ChildRef, error) {
	if c.failOnCreate == c.childCreates+1 {
		c.failOnCreate = 0
		return ChildRef{}, fmt.Errorf("simulated interruption")
	}
	c.childCreates++
	ref := ChildRef{Number: 100 + c.childCreates, ID: int64(200 + c.childCreates)}
	if c.childRefs == nil {
		c.childRefs = make(map[string]ChildRef)
	}
	c.childRefs[title] = ref
	return ref, nil
}
func (c *stepClient) FindChildByTitle(_ int, title string) (ChildRef, bool, error) {
	ref, ok := c.childRefs[title]
	return ref, ok, nil
}
func (c *stepClient) HasSubIssueLink(_ int, id int64) (bool, error) {
	return c.subLinks[id], nil
}
func (c *stepClient) LinkSubIssue(_ int, id int64) error {
	if c.subLinks == nil {
		c.subLinks = make(map[int64]bool)
	}
	c.subLinks[id] = true
	return nil
}
func (c *stepClient) HasBlockedByEdge(child int, blocker int64) (bool, error) {
	return c.edges[[2]int64{int64(child), blocker}], nil
}
func (c *stepClient) AddBlockedByEdge(child int, blocker int64) error {
	if c.edges == nil {
		c.edges = make(map[[2]int64]bool)
	}
	c.edges[[2]int64{int64(child), blocker}] = true
	return nil
}

func writeAgent(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func stepRunner(writer, reviewer string, dir string) *runner.Runner {
	return &runner.Runner{WriterCmd: writer, ReviewCmd: reviewer, ReviewSet: true, Dir: dir}
}

func stepPublishOptions(t *testing.T, branch string) publication.PublishOptions {
	t.Helper()
	dir := t.TempDir()
	return publication.PublishOptions{
		LockPath: filepath.Join(dir, "lock"), PendingPath: filepath.Join(dir, "pending"), Branch: branch,
		Title: "ticket work", Previous: "-",
	}
}

type lockProbeClient struct {
	*stepClient
	path    string
	blocked bool
}

func (c *lockProbeClient) LoadTicket(number int) (StepTicket, error) {
	lock, err := publication.AcquireTicketLock(c.path)
	c.blocked = errors.Is(err, publication.ErrLocked)
	if lock != nil {
		_ = lock.Close()
	}
	return c.stepClient.LoadTicket(number)
}

func TestRunStepKeepsTicketLockThroughWriterAndReleasesItOnReturn(t *testing.T) {
	pub := stepPublishOptions(t, "ticket/18")
	c := &lockProbeClient{stepClient: &stepClient{issue: StepTicket{Number: 18}}, path: pub.LockPath}
	writer := writeAgent(t, "writer", "echo 'Question: clarify the request'")
	result, err := RunStep(context.Background(), StepOptions{
		Job: "ticket", Issue: 18, Branch: "ticket/18", Prompt: "work",
		Runner: stepRunner(writer, "", t.TempDir()), Client: c, Publish: pub,
	})
	if err != nil || result.Action != "waiting" || !c.blocked {
		t.Fatalf("result=%+v blocked=%v err=%v", result, c.blocked, err)
	}
	lock, err := publication.AcquireTicketLock(pub.LockPath)
	if err != nil {
		t.Fatalf("RunStep did not release its lock on return: %v", err)
	}
	_ = lock.Close()
}

func TestRunStepRepairsRedPRWithLoadedTicketAndPublishesCheckedCandidate(t *testing.T) {
	base := strings.Repeat("1", 40)
	c := &stepClient{
		issue: StepTicket{Number: 12, Title: "Fix fee", Body: "### Do not touch\n- SNIPPETS.md"},
		base:  base, candidates: []string{strings.Repeat("2", 40), strings.Repeat("3", 40)}, previous: "-", createdPR: 88,
	}
	promptPath := filepath.Join(t.TempDir(), "prompts")
	writer := writeAgent(t, "writer", "printf '%s\\n---\\n' \"$1\" >> '"+promptPath+"'; echo 'Fixed fee rounding'")
	reviewCount := filepath.Join(t.TempDir(), "review-count")
	reviewer := writeAgent(t, "reviewer", "n=0; [ ! -f '"+reviewCount+"' ] || n=$(cat '"+reviewCount+"'); n=$((n+1)); echo $n > '"+reviewCount+"'; if [ $n = 1 ]; then printf '%s' '{\"findings\":[{\"severity\":\"important\",\"message\":\"round fee\"}]}' ; else printf '%s' '{\"findings\":[]}' ; fi")

	result, err := RunStep(context.Background(), StepOptions{
		Job: "red-pr-repair", Issue: 12, Branch: "ticket/12", Title: "Fix fee", Body: "repairing red draft",
		Prompt: "Repair red check", ReviewPrompt: "Review ticket", Checks: []string{"scripts/check.sh"}, StrictPaths: true,
		Runner: stepRunner(writer, reviewer, t.TempDir()), Client: c, Publish: stepPublishOptions(t, "ticket/12"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Action != "published" || result.ReviewState != "clean" || result.Repairs != 1 || result.PRNumber != 88 {
		t.Fatalf("result = %+v", result)
	}
	if len(c.loaded) != 1 || c.loaded[0] != 12 || !strings.Contains(mustRead(t, promptPath), "SNIPPETS.md") {
		t.Fatalf("repair did not receive loaded ticket context: loaded=%v", c.loaded)
	}
	if len(c.checks) != 2 || c.pushes != 1 || c.creates != 1 {
		t.Fatalf("checks=%v pushes=%d creates=%d", c.checks, c.pushes, c.creates)
	}
}

func TestRunStepRefusesProtectedEditOnRedPRRepair(t *testing.T) {
	c := &stepClient{
		issue: StepTicket{Number: 12, Title: "Fix fee", Body: "### Do not touch\n- SNIPPETS.md"},
		base:  strings.Repeat("1", 40), candidates: []string{strings.Repeat("2", 40)},
		changedPaths: []string{"SNIPPETS.md"}, previous: "-",
	}
	writer := writeAgent(t, "writer", "echo 'changed protected file'")
	reviewer := writeAgent(t, "reviewer", "printf '%s' '{\"findings\":[]}'")
	_, err := RunStep(context.Background(), StepOptions{
		Job: "red-pr-repair", Issue: 12, Branch: "ticket/12", Title: "Fix fee", Prompt: "repair",
		Checks: []string{"scripts/check.sh"}, StrictPaths: true, Runner: stepRunner(writer, reviewer, t.TempDir()),
		Client: c, Publish: stepPublishOptions(t, "ticket/12"),
	})
	if err == nil || !strings.Contains(err.Error(), "protected paths") {
		t.Fatalf("protected edit error = %v", err)
	}
	if len(c.loaded) != 1 || c.pushes != 0 || c.creates != 0 {
		t.Fatalf("loaded=%v pushes=%d creates=%d", c.loaded, c.pushes, c.creates)
	}
}

func TestRunStepQuestionWaitsForOwner(t *testing.T) {
	c := &stepClient{issue: StepTicket{Number: 14, Title: "Pick behavior"}, createdPR: 88}
	writer := writeAgent(t, "writer", "echo 'Question: should this preserve empty values?' ")
	reviewer := writeAgent(t, "reviewer", "printf '%s' '{\"findings\":[]}'")
	result, err := RunStep(context.Background(), StepOptions{
		Job: "ticket", Issue: 14, Branch: "ticket/14", Prompt: "work", Runner: stepRunner(writer, reviewer, t.TempDir()),
		Client: c, Publish: stepPublishOptions(t, "ticket/14"),
	})
	if err != nil || result.Action != "waiting" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if len(c.questions) != 1 || !strings.Contains(c.questions[0], "issue=14 pr=0") || c.pushes != 0 || c.creates != 0 || c.candidate != 0 {
		t.Fatalf("questions=%v candidate=%d pushes=%d creates=%d", c.questions, c.candidate, c.pushes, c.creates)
	}
}

func TestRunStepPRQuestionLoadsTicketAndWaitsWithoutPublishing(t *testing.T) {
	c := &stepClient{issue: StepTicket{Number: 14, Title: "Pick behavior"}}
	writer := writeAgent(t, "writer", "echo 'Question: which behavior should this preserve?' ")
	reviewer := writeAgent(t, "reviewer", "printf '%s' '{\"findings\":[]} '")
	result, err := RunStep(context.Background(), StepOptions{
		Job: "red-pr-repair", Issue: 14, PRNumber: 81, Branch: "ticket/14", Prompt: "repair",
		Runner: stepRunner(writer, reviewer, t.TempDir()), Client: c, Publish: stepPublishOptions(t, "ticket/14"),
	})
	if err != nil || result.Action != "waiting" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if len(c.loaded) != 1 || len(c.questions) != 1 || !strings.Contains(c.questions[0], "issue=14 pr=81") || c.pushes != 0 || c.creates != 0 {
		t.Fatalf("loaded=%v questions=%v pushes=%d creates=%d", c.loaded, c.questions, c.pushes, c.creates)
	}
}

func TestRunStepProseReviewPublishesFailedState(t *testing.T) {
	c := &stepClient{
		issue: StepTicket{Number: 7, Title: "Fix review"}, base: strings.Repeat("1", 40),
		candidates: []string{strings.Repeat("2", 40)}, previous: "-", createdPR: 91,
	}
	writer := writeAgent(t, "writer", "echo 'Update code'")
	reviewer := writeAgent(t, "reviewer", "echo 'Looks good, no findings.'")
	result, err := RunStep(context.Background(), StepOptions{
		Job: "review-comments", Issue: 7, Branch: "ticket/7", Title: "Fix review", Prompt: "answer comments", ReviewPrompt: "Review the candidate",
		Checks: []string{"scripts/check.sh"}, StrictPaths: true, Runner: stepRunner(writer, reviewer, t.TempDir()),
		Client: c, Publish: stepPublishOptions(t, "ticket/7"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ReviewState != "failed" || !strings.Contains(result.Body, "review failed") || c.creates != 1 {
		t.Fatalf("review state=%q body=%q creates=%d", result.ReviewState, result.Body, c.creates)
	}
}

func TestCleanupUsesSharedStepAndPublishDoor(t *testing.T) {
	c := &stepClient{base: strings.Repeat("1", 40), candidates: []string{strings.Repeat("2", 40)}, previous: "-", createdPR: 92}
	writer := writeAgent(t, "writer", "echo 'Remove stale generated file'")
	reviewer := writeAgent(t, "reviewer", "printf '%s' '{\"findings\":[]}'")
	result, err := RunStep(context.Background(), StepOptions{
		Job: "cleanup", Branch: "upkeep/cleanup", Title: "Upkeep: cleanup", Prompt: "clean up",
		Checks: []string{"scripts/check.sh"}, StrictPaths: true, Runner: stepRunner(writer, reviewer, t.TempDir()),
		Client: c, Publish: stepPublishOptions(t, "upkeep/cleanup"),
	})
	if err != nil || result.Action != "published" || result.PRNumber != 92 || c.pushes != 1 || c.creates != 1 {
		t.Fatalf("result=%+v pushes=%d creates=%d err=%v", result, c.pushes, c.creates, err)
	}
	if len(c.loaded) != 0 {
		t.Fatalf("cleanup unexpectedly loaded ticket: %v", c.loaded)
	}
}

func TestRunStepResumesEpicAfterSecondChildCreateFails(t *testing.T) {
	c := &stepClient{issue: StepTicket{Number: 20, Title: "Epic"}, failOnCreate: 2}
	writer := writeAgent(t, "writer", "cat <<'EOF'\nTask: First\n### Done when\n- works\nTask: Second\n### Done when\n- done\nEOF")
	state := filepath.Join(t.TempDir(), "upkeep-split-20")
	opts := StepOptions{Job: "ticket", Issue: 20, Branch: "ticket/20", SplitDir: state, Prompt: "split epic", Runner: stepRunner(writer, "", t.TempDir()), Client: c, Publish: stepPublishOptions(t, "ticket/20")}
	result, err := RunStep(context.Background(), opts)
	if err == nil || result.Action != "epic_split" || c.childCreates != 1 {
		t.Fatalf("first split result=%+v creates=%d err=%v", result, c.childCreates, err)
	}
	opts.ResumeSplit = true
	result, err = RunStep(context.Background(), opts)
	if err != nil || result.Action != "epic_split" || c.childCreates != 2 {
		t.Fatalf("resume result=%+v creates=%d err=%v", result, c.childCreates, err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("completed split state remains: %v", err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
