package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestUpkeepDoesNotOpenTwoPullRequestsForOneTicket(t *testing.T) {
	f := newTicketFixture(t)
	if out, err := runTicket(f, `echo first >result; echo Done`); err != nil {
		t.Fatalf("first ticket run exited %d: %s", shellStatus(err), out)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.remote, "show", "ticket/1:result"))); got != "first" {
		t.Fatalf("draft branch is missing writer output: %q", got)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.remote, "log", "-1", "--format=%s", "ticket/1"))); got != "Ticket one" {
		t.Fatalf("draft commit subject did not come from ticket title: %q", got)
	}
	if status := strings.TrimSpace(string(gitRun(t, f.project, "status", "--porcelain"))); status != "" {
		t.Fatalf("upkeep changed the operator checkout: %q", status)
	}
	out, err := runTicket(f, `echo second >other; echo Done`)
	if shellStatus(err) != 1 || !strings.Contains(string(out), "#1: already has an open pull request") {
		t.Fatalf("open ticket was not skipped: exit=%d output=%s", shellStatus(err), out)
	}
	if got := lineCount(t, filepath.Join(f.hub, "drafts")); got != 1 || lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
		t.Fatalf("opened %d drafts after %d writer calls", got, lineCount(t, filepath.Join(f.hub, "writer-calls")))
	}
}

func TestUpkeepSkipsUnansweredOldestTicketAndPublishesNext(t *testing.T) {
	f := newTicketFixture(t)
	writeFile(t, f.hub, "issues/3", "Older ticket\nWaiting on an answer\n", 0o644)
	writeFile(t, f.hub, "issues/3.comment", "Question: which amount?\n", 0o644)
	writeFile(t, f.hub, "issues/12", "Ready ticket\nMake the change\n", 0o644)
	writeFile(t, f.hub, "issues/12.comments", "", 0o644)
	writeFile(t, f.hub, "issue-list", "3\n12\n", 0o644)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO": `echo chosen >result; echo Done`,
	}), "upkeep", "ticket")
	if err != nil {
		t.Fatalf("next eligible ticket was not processed: exit=%d output=%s", shellStatus(err), out)
	}
	if !remoteBranchExists(f, "ticket/12") || remoteBranchExists(f, "ticket/3") || lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
		t.Fatal("an unanswered ticket blocked or duplicated the next eligible ticket")
	}
}

func TestUpkeepSkipsActivelyLockedOldestTicket(t *testing.T) {
	f := newTicketFixture(t)
	writeFile(t, f.hub, "issues/2", "Next ticket\nMake the change\n", 0o644)
	writeFile(t, f.hub, "issues/2.comments", "", 0o644)
	writeFile(t, f.hub, "issue-list", "1\n2\n", 0o644)
	lock := filepath.Join(f.project, ".git", "upkeep-lock-ticket-1")
	writeFile(t, f.project, ".git/upkeep-lock-ticket-1", strconv.Itoa(os.Getpid()), 0o644)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO": `echo next >result; echo Done`,
	}), "upkeep", "ticket")
	if err != nil {
		t.Fatalf("next unlocked ticket was not processed: exit=%d output=%s", shellStatus(err), out)
	}
	if !remoteBranchExists(f, "ticket/2") || remoteBranchExists(f, "ticket/1") || !fileExists(lock) {
		t.Fatal("active lock did not keep the oldest ticket out of the queue")
	}
}

func TestUpkeepAsksAfterThreeRedRuns(t *testing.T) {
	f := newTicketFixture(t)
	for i := 0; i < 3; i++ {
		out, err := runTicket(f, `echo bad >check.fail`)
		if shellStatus(err) != 1 {
			t.Fatalf("red run %d exited %d: %s", i+1, shellStatus(err), out)
		}
	}
	comment, err := os.ReadFile(filepath.Join(f.hub, "issues", "1.comment"))
	if err != nil || !strings.HasPrefix(string(comment), "Question:") {
		t.Fatalf("repeated red run did not ask for guidance: %q err=%v", comment, err)
	}
	if remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("red ticket was published")
	}
}

func TestUpkeepPreservesQuestionAndWaitsForAnswer(t *testing.T) {
	f := newTicketFixture(t)
	out, err := runTicket(f, `echo "Question: which amount should I use?"`)
	if err != nil {
		t.Fatalf("question run exited %d: %s", shellStatus(err), out)
	}
	comment, err := os.ReadFile(filepath.Join(f.hub, "issues", "1.comment"))
	if err != nil || !strings.Contains(string(comment), "Question: which amount should I use?") {
		t.Fatalf("question was dropped: comment=%q err=%v", comment, err)
	}
	out, err = runTicket(f, `echo should-not-run >>result`)
	if shellStatus(err) != 1 || !strings.Contains(string(out), "#1: waiting for my answer") || lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
		t.Fatalf("unanswered question was not held: exit=%d output=%s", shellStatus(err), out)
	}
	if fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("ticket with an unanswered question was published")
	}
}

func TestUpkeepRecoversInterruptedWriterWork(t *testing.T) {
	f := newTicketFixture(t)
	cmd, outputFile := startInterruptedTicket(t, f)
	writerPID := waitForInterruptedWriter(t, f, cmd, outputFile)
	out, err := runTicket(f, `echo competitor >competitor.txt`)
	if shellStatus(err) != 1 || lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
		t.Fatalf("competing ticket run was not held by the active lock: exit=%d output=%s", shellStatus(err), out)
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	_ = syscall.Kill(writerPID, syscall.SIGTERM)
	if err := cmd.Wait(); err == nil {
		t.Fatal("interrupted upkeep exited successfully")
	}
	_ = outputFile.Close()
	receipt := filepath.Join(f.project, ".git", "upkeep-wip-1")
	state, err := os.ReadFile(receipt)
	if err != nil || !strings.Contains(string(state), "stage=interrupted") {
		t.Fatalf("interrupted work was not recorded: %q err=%v", state, err)
	}
	if strings.Contains(string(state), "saved") || fileExists(filepath.Join(f.project, ".git", "upkeep-work-1")) {
		t.Fatal("recovery receipt exposed work contents or left a working copy behind")
	}
	if fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("interrupted work was published")
	}
	out, err = runTicket(f, `test "$(cat interrupted.txt)" = saved; echo resumed >after.txt; echo Recovered`)
	if err != nil || !strings.Contains(string(out), "resuming recovery: ticket=1") {
		t.Fatalf("retry did not resume work: exit=%d output=%s", shellStatus(err), out)
	}
	if got := string(gitRun(t, f.remote, "show", "ticket/1:interrupted.txt")); strings.TrimSpace(got) != "saved" {
		t.Fatalf("interrupted change was lost: %q", got)
	}
	if got := string(gitRun(t, f.remote, "show", "ticket/1:after.txt")); strings.TrimSpace(got) != "resumed" {
		t.Fatalf("resumed writer change missing: %q", got)
	}
	if fileExists(filepath.Join(f.project, ".git", "upkeep-wip-1")) || fileExists(filepath.Join(f.project, ".git", "upkeep-wip-1.d")) {
		t.Fatal("recovered work left recovery state behind")
	}
}
