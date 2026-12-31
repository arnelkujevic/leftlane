package acceptance

import (
	"archive/tar"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

func TestUpkeepDoesNotSendOperatorGuideToWriter(t *testing.T) {
	f := newTicketFixture(t)
	if out, err := runTicket(f, `echo Done`); err != nil {
		t.Fatalf("ticket run exited %d: %s", shellStatus(err), out)
	}
	prompt, err := os.ReadFile(filepath.Join(f.hub, "prompt"))
	if err != nil {
		t.Fatal(err)
	}
	guide, err := os.ReadFile(filepath.Join(repoRoot(), "docs", "operate.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(prompt), "OPERATE.md") || strings.Contains(string(prompt), string(guide)) {
		t.Fatal("operator guide was sent to the writer")
	}
}

func TestUpkeepWarnsBeforePublishingProtectedPermissionChanges(t *testing.T) {
	f := newTicketFixture(t)
	out, err := runTicket(f, `mkdir -p .claude; printf '{"permissions":{}}\n' >.claude/settings.json`)
	if err != nil {
		t.Fatalf("permission change exited %d: %s", shellStatus(err), out)
	}
	body, err := os.ReadFile(filepath.Join(f.hub, "body"))
	if err != nil {
		t.Fatal(err)
	}
	const warning = "It changes what decides what passes, read this first: .claude/settings.json"
	if !strings.Contains(string(body), warning) {
		t.Fatalf("draft omitted protected permission warning %q: %s", warning, body)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.remote, "show", "ticket/1:.claude/settings.json"))); got != `{"permissions":{}}` {
		t.Fatalf("draft branch omitted permission change: %q", got)
	}
}

func TestUpkeepMarksDraftUnreviewedWhenSecondLookFails(t *testing.T) {
	f := newTicketFixture(t)
	writeFile(t, f.project, ".agents/review.md", "Review every change.\n", 0o644)
	gitRun(t, f.project, "add", ".agents/review.md")
	gitRun(t, f.project, "commit", "-qm", "enable second look")
	gitRun(t, f.project, "push", "-q", "origin", "HEAD:main")
	reviewer := filepath.Join(f.binDir, "reviewer")
	writeFile(t, f.binDir, "reviewer", "#!/bin/sh\necho called >>\"$HUB/review-calls\"\necho unavailable >&2\nexit 1\n", 0o755)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO":           `echo Done >result`,
		"REVIEW_AGENT": reviewer,
	}), "upkeep", "ticket", "1")
	if err != nil {
		t.Fatalf("ticket run exited %d: %s", shellStatus(err), out)
	}
	if lineCount(t, filepath.Join(f.hub, "review-calls")) != 1 {
		log, _ := os.ReadFile(filepath.Join(f.hub, "gh.log"))
		t.Fatalf("configured reviewer did not run: output=%s gh=%s", out, log)
	}
	body, err := os.ReadFile(filepath.Join(f.hub, "body"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"It failed, nobody has looked at this.",
		"it is unknown whether Important findings are still open",
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("unreviewed draft omitted %q: %s", want, body)
		}
	}
}

func TestUpkeepPausesAfterThreeRedChecksUntilAnswered(t *testing.T) {
	f := newTicketFixture(t)
	for attempt := 1; attempt <= 3; attempt++ {
		out, err := runTicket(f, `touch check.fail`)
		if shellStatus(err) != 1 || !strings.Contains(string(out), "scripts/check.sh is red") {
			t.Fatalf("red attempt %d exited %d: %s", attempt, shellStatus(err), out)
		}
	}
	question, err := os.ReadFile(filepath.Join(f.hub, "issues", "1.comment"))
	if err != nil || !strings.HasPrefix(string(question), "Question: my change was red three times on this machine") {
		t.Fatalf("third red run did not pause for the owner: comment=%q err=%v", question, err)
	}
	writers := lineCount(t, filepath.Join(f.hub, "writer-calls"))
	out, err := runTicket(f, `echo should-not-run >result`)
	if shellStatus(err) != 1 || !strings.Contains(string(out), "#1: waiting for my answer") || lineCount(t, filepath.Join(f.hub, "writer-calls")) != writers {
		t.Fatalf("unanswered red question did not hold the ticket: exit=%d output=%s", shellStatus(err), out)
	}
	writeFile(t, f.hub, "issues/1.comment", "Use the existing check and try again.\n", 0o644)
	out, err = runTicket(f, `echo fixed >result`)
	if err != nil || !fileExists(filepath.Join(f.hub, "created")) {
		t.Fatalf("owner answer did not resume the ticket: exit=%d output=%s", shellStatus(err), out)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.remote, "show", "ticket/1:result"))); got != "fixed" {
		t.Fatalf("resumed draft omitted the owner's fix: %q", got)
	}
}

func TestUpkeepRunsReportsReceiptAndMedian(t *testing.T) {
	f := newTicketFixture(t)
	if out, err := runTicket(f, `echo Done >result`); err != nil {
		t.Fatalf("ticket run exited %d: %s", shellStatus(err), out)
	}
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(nil), "upkeep", "runs")
	if err != nil {
		t.Fatalf("runs exited %d: %s", shellStatus(err), out)
	}
	for _, want := range []string{
		"utc\tjob\tnumber\toutcome\tseconds\tfirst_seconds\treview_seconds\timportant\tkept",
		"ticket\t1\topened\t",
		"1 runs, 1 opened, 0 Important found, 0 repairs kept, median ",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("run report omitted %q: %s", want, out)
		}
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
		t.Fatal("reading receipts started another writer")
	}
}

func TestUpkeepBudgetExhaustionKeepsReceiptAndBlocksRetry(t *testing.T) {
	f := newTicketFixture(t)
	env := f.baseEnv(map[string]string{
		"AGENT_BUDGET_SECONDS": "1",
		"DO":                   `echo saved >result; sleep 3`,
		"LIMIT":                "5",
	})
	out, err := shellEntryPoint(f.project).run(context.Background(), env, "upkeep", "ticket", "1")
	if shellStatus(err) != 1 || !strings.Contains(string(out), "was used up") {
		t.Fatalf("exhausted budget exited %d: %s", shellStatus(err), out)
	}
	receipt := filepath.Join(f.project, ".git", "upkeep-wip-1")
	state, err := os.ReadFile(receipt)
	if err != nil || !strings.Contains(string(state), "stage=budget") {
		t.Fatalf("budget receipt missing: state=%q err=%v", state, err)
	}
	if !fileExists(filepath.Join(f.project, ".git", "upkeep-wip-1.d")) || remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("budget exhaustion lost work or published an unfinished draft")
	}
	retained := readTarEntry(t, filepath.Join(f.project, ".git", "upkeep-wip-1.d", "untracked.tar"), "result")
	if strings.TrimSpace(string(retained)) != "saved" {
		t.Fatalf("budget archive lost the writer's change: result=%q", retained)
	}
	writers := lineCount(t, filepath.Join(f.hub, "writer-calls"))
	out, err = shellEntryPoint(f.project).run(context.Background(), env, "upkeep", "ticket", "1")
	if shellStatus(err) != 1 || lineCount(t, filepath.Join(f.hub, "writer-calls")) != writers || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatalf("retry after budget exhaustion started work or published: exit=%d output=%s", shellStatus(err), out)
	}
}

func readTarEntry(t *testing.T, archivePath, name string) []byte {
	t.Helper()
	archive, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = archive.Close() }()
	reader := tar.NewReader(archive)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == name {
			data, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
	}
}

func TestServerRuleStopsDirectMainPushAfterLocalHookBypass(t *testing.T) {
	f := newFixture(t, "main")
	f.addProjectFile(t, "base", "base\n")
	f.commitAndPush(t, "base")
	gitRun(t, f.project, "checkout", "-qb", "work")
	f.addProjectFile(t, "first", "unreviewed one\n")
	gitRun(t, f.project, "add", "first")
	gitRun(t, f.project, "commit", "-qm", "first unreviewed change")
	gitRun(t, f.project, "push", "--no-verify", "origin", "HEAD:main")

	before := strings.TrimSpace(string(gitRun(t, f.project, "--git-dir", f.remote, "rev-parse", "refs/heads/main")))
	writeFile(t, f.remote, "hooks/update", "#!/bin/sh\n[ \"$1\" != refs/heads/main ] || { echo 'main: only through a pull request' >&2; exit 1; }\n", 0o755)
	if err := os.Chmod(filepath.Join(f.remote, "hooks", "update"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.addProjectFile(t, "second", "unreviewed two\n")
	gitRun(t, f.project, "add", "second")
	gitRun(t, f.project, "commit", "-qm", "second unreviewed change")
	cmd := proc.Command("git", "push", "--no-verify", "origin", "HEAD:main")
	cmd.Dir = f.project
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "remote rejected") {
		t.Fatalf("server rule did not stop direct push: exit=%d output=%s", shellStatus(err), out)
	}
	after := strings.TrimSpace(string(gitRun(t, f.project, "--git-dir", f.remote, "rev-parse", "refs/heads/main")))
	if after != before {
		t.Fatalf("server rule changed main from %s to %s", before, after)
	}
}
