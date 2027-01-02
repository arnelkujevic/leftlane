package acceptance

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestUpkeepSkipsClosedAndUnownedRequestedTickets(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		want   string
	}{
		{name: "closed", status: "CLOSED me\n", want: "#1: closed"},
		{name: "unowned", status: "OPEN stranger\n", want: "#1: not mine"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTicketFixture(t)
			installUpkeepGHOverrides(t, f)
			writeFile(t, f.hub, "issues/1.status", tc.status, 0o644)

			out, err := runUpkeepTicket(f, 1, `echo should-not-run >result`)
			if shellStatus(err) != 1 || !strings.Contains(string(out), tc.want) {
				t.Fatalf("ineligible ticket exited %d: %s", shellStatus(err), out)
			}
			if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 || fileExists(filepath.Join(f.project, ".git", "upkeep-lock-ticket-1")) || remoteBranchExists(f, "ticket/1") {
				t.Fatal("ineligible ticket started work or left publication state")
			}
		})
	}
}

func TestUpkeepSelectsNextUnblockedTicket(t *testing.T) {
	f := newTicketFixture(t)
	installUpkeepGHOverrides(t, f)
	writeFile(t, f.hub, "issue-list", "2\n3\n", 0o644)
	writeFile(t, f.hub, "issues/2", "Blocked ticket\nWait for its dependency\n", 0o644)
	writeFile(t, f.hub, "issues/2.comments", "", 0o644)
	writeFile(t, f.hub, "waits-2", "0 1\n", 0o644)
	writeFile(t, f.hub, "issues/3", "Ready ticket\nMake the change\n", 0o644)
	writeFile(t, f.hub, "issues/3.comments", "", 0o644)

	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO": `echo chosen >result; echo Done`,
	}), "upkeep", "ticket")
	if err != nil {
		t.Fatalf("next eligible ticket exited %d: %s", shellStatus(err), out)
	}
	if !remoteBranchExists(f, "ticket/3") || remoteBranchExists(f, "ticket/2") {
		t.Fatal("queue did not skip the blocked ticket")
	}
	drafts, readErr := os.ReadFile(filepath.Join(f.hub, "drafts"))
	if readErr != nil || !strings.Contains(string(drafts), "ticket/3 Ready ticket") {
		t.Fatalf("queue opened the wrong ticket: %q err=%v", drafts, readErr)
	}
}

func TestUpkeepRejectsOwnerCommentsThatExceedPromptBudgets(t *testing.T) {
	for _, tc := range []struct {
		name     string
		comments []string
		review   bool
	}{
		{name: "writer bytes", comments: []string{strings.Repeat("w", 16001)}},
		{name: "reviewer multibyte bytes", comments: []string{strings.Repeat("€", 1334)}, review: true},
		{name: "reviewer omission marker", comments: []string{"older12345", strings.Repeat("r", 3990)}, review: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTicketFixture(t)
			installUpkeepGHOverrides(t, f)
			writeOwnerComments(t, f, 1, tc.comments...)
			if tc.review {
				enableUpkeepReview(t, f)
			}

			out, err := runUpkeepTicket(f, 1, `echo should-not-run >result`)
			if shellStatus(err) != 1 || !strings.Contains(string(out), "too large") {
				t.Fatalf("oversized comments exited %d: %s", shellStatus(err), out)
			}
			question, readErr := os.ReadFile(filepath.Join(f.hub, "issues", "1.comment"))
			if readErr != nil || !strings.HasPrefix(string(question), "Question:") {
				t.Fatalf("oversized comment did not ask for guidance: %q err=%v", question, readErr)
			}
			if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 || fileExists(filepath.Join(f.project, ".git", "upkeep-lock-ticket-1")) || fileExists(filepath.Join(f.hub, "created")) {
				t.Fatal("oversized comments started work or left a lock or draft")
			}
		})
	}
}

func TestUpkeepKeepsNewestOwnerCommentWithinReviewerBudget(t *testing.T) {
	f := newTicketFixture(t)
	installUpkeepGHOverrides(t, f)
	enableUpkeepReview(t, f)
	writeOwnerComments(t, f, 1, "OLDER_OWNER_COMMENT "+strings.Repeat("o", 4200), "NEWEST_OWNER_DECISION: €5")
	writeFile(t, f.binDir, "agent", `#!/bin/sh
case "$1" in
  *"git diff "*) printf '%s\n' "$1" >"$HUB/review-prompt"; echo "Nothing found"; exit ;;
esac
echo call >>"$HUB/writer-calls"
printf '%s\n' "$1" >"$HUB/prompt"
eval "$DO"
`, 0o755)

	if out, err := runUpkeepTicket(f, 1, `echo result >result; echo Done`); err != nil {
		t.Fatalf("bounded comment run exited %d: %s", shellStatus(err), out)
	}
	writer, writerErr := os.ReadFile(filepath.Join(f.hub, "prompt"))
	reviewer, reviewerErr := os.ReadFile(filepath.Join(f.hub, "review-prompt"))
	if writerErr != nil || !strings.Contains(string(writer), "OLDER_OWNER_COMMENT") || !strings.Contains(string(writer), "NEWEST_OWNER_DECISION: €5") {
		t.Fatalf("writer did not receive complete owner history: %q err=%v", writer, writerErr)
	}
	if reviewerErr != nil || strings.Contains(string(reviewer), "OLDER_OWNER_COMMENT") || !strings.Contains(string(reviewer), "[earlier comments omitted]") || !strings.Contains(string(reviewer), "NEWEST_OWNER_DECISION: €5") {
		t.Fatalf("reviewer did not keep newest owner decision within budget: %q err=%v", reviewer, reviewerErr)
	}
}

func installUpkeepGHOverrides(t *testing.T, f *fixture) {
	t.Helper()
	base := filepath.Join(f.hub, "gh-base")
	if err := os.Rename(filepath.Join(f.binDir, "gh"), base); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.binDir, "gh", `#!/bin/sh
case "$1 $2" in
  "issue view")
    issue=$3
    case "$*" in
      *"state,author"*)
        [ ! -f "$HUB/issues/$issue.status" ] || cat "$HUB/issues/$issue.status"
        [ -f "$HUB/issues/$issue.status" ] || echo "OPEN me"
        exit 0 ;;
      *comments*)
        if [ -f "$HUB/issues/$issue.comment-lines" ]; then cat "$HUB/issues/$issue.comment-lines"; exit 0; fi ;;
    esac ;;
  "api repos/{owner}/{repo}/issues/"*)
    case "$2" in */sub_issues|*/dependencies/blocked_by) ;; *)
      issue=${2##*/}
      [ ! -f "$HUB/waits-$issue" ] || cat "$HUB/waits-$issue"
      [ -f "$HUB/waits-$issue" ] || echo "0 0"
      exit 0 ;;
    esac ;;
esac
exec "$HUB/gh-base" "$@"
`, 0o755)
}

func writeOwnerComments(t *testing.T, f *fixture, issue int, comments ...string) {
	t.Helper()
	var lines strings.Builder
	for _, comment := range comments {
		encoded, err := json.Marshal(comment)
		if err != nil {
			t.Fatal(err)
		}
		lines.Write(encoded)
		lines.WriteByte('\n')
	}
	writeFile(t, f.hub, filepath.Join("issues", strconv.Itoa(issue)+".comment-lines"), lines.String(), 0o644)
}

func enableUpkeepReview(t *testing.T, f *fixture) {
	t.Helper()
	writeFile(t, f.project, ".agents/review.md", "Review the ticket change.\n", 0o644)
	gitRun(t, f.project, "add", ".agents/review.md")
	gitRun(t, f.project, "commit", "-m", "enable review")
	gitRun(t, f.project, "push", "origin", "main")
}

func runUpkeepTicket(f *fixture, issue int, action string) ([]byte, error) {
	return shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{"DO": action}), "upkeep", "ticket", strconv.Itoa(issue))
}
