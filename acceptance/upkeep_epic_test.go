package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpkeepSplitsEpicIntoOrderedSubIssues(t *testing.T) {
	f := newTicketFixture(t)
	installUpkeepGHOverrides(t, f)
	writeUpkeepEpic(t, f)

	out, err := runUpkeepTicket(f, 1, epicAnswer)
	if err != nil {
		t.Fatalf("epic split exited %d: %s", shellStatus(err), out)
	}
	made, readErr := os.ReadFile(filepath.Join(f.hub, "made"))
	if readErr != nil || strings.TrimSpace(string(made)) != "title=A\ntitle=B\ntitle=C" {
		t.Fatalf("epic tasks were not created in order: %q err=%v", made, readErr)
	}
	links, readErr := os.ReadFile(filepath.Join(f.hub, "links"))
	wantLinks := "api repos/{owner}/{repo}/issues/1/sub_issues -F sub_issue_id=901\napi repos/{owner}/{repo}/issues/1/sub_issues -F sub_issue_id=902\napi repos/{owner}/{repo}/issues/22/dependencies/blocked_by -F issue_id=901\napi repos/{owner}/{repo}/issues/1/sub_issues -F sub_issue_id=903\napi repos/{owner}/{repo}/issues/23/dependencies/blocked_by -F issue_id=902"
	if readErr != nil || strings.TrimSpace(string(links)) != wantLinks {
		t.Fatalf("epic task dependency chain was not preserved: %q err=%v", links, readErr)
	}
	if remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("epic split opened a draft instead of creating linked tasks")
	}
}

func TestUpkeepResumesEpicSplitAfterIssueCreationFailure(t *testing.T) {
	f := newTicketFixture(t)
	installUpkeepGHOverrides(t, f)
	installEpicCreateFailure(t, f)
	writeUpkeepEpic(t, f)

	out, err := runUpkeepTicket(f, 1, epicAnswer)
	if shellStatus(err) != 1 || !strings.Contains(string(out), "- B") || !strings.Contains(string(out), "- C") || strings.Contains(string(out), "- A") {
		t.Fatalf("partial split did not name only remaining tasks: exit=%d output=%s", shellStatus(err), out)
	}
	made, readErr := os.ReadFile(filepath.Join(f.hub, "made"))
	if readErr != nil || strings.TrimSpace(string(made)) != "title=A" {
		t.Fatalf("partial split created the wrong tasks: %q err=%v", made, readErr)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
		t.Fatal("initial split did not make exactly one writer call")
	}

	if err := os.Remove(filepath.Join(f.hub, "fail-issue-create-at")); err != nil {
		t.Fatal(err)
	}
	out, err = runUpkeepTicket(f, 1, `echo should-not-run >result`)
	if err != nil {
		t.Fatalf("split continuation exited %d: %s", shellStatus(err), out)
	}
	made, readErr = os.ReadFile(filepath.Join(f.hub, "made"))
	if readErr != nil || strings.TrimSpace(string(made)) != "title=A\ntitle=B\ntitle=C" {
		t.Fatalf("continued split duplicated or lost tasks: %q err=%v", made, readErr)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
		t.Fatal("split continuation called the writer again")
	}
	links, readErr := os.ReadFile(filepath.Join(f.hub, "links"))
	wantLinks := "api repos/{owner}/{repo}/issues/1/sub_issues -F sub_issue_id=901\napi repos/{owner}/{repo}/issues/1/sub_issues -F sub_issue_id=902\napi repos/{owner}/{repo}/issues/22/dependencies/blocked_by -F issue_id=901\napi repos/{owner}/{repo}/issues/1/sub_issues -F sub_issue_id=903\napi repos/{owner}/{repo}/issues/23/dependencies/blocked_by -F issue_id=902"
	if readErr != nil || strings.TrimSpace(string(links)) != wantLinks {
		t.Fatalf("continued split duplicated or lost dependency links: %q err=%v", links, readErr)
	}
}

func TestUpkeepResumesEpicSplitAfterSubIssueLinkFailure(t *testing.T) {
	f := newTicketFixture(t)
	installUpkeepGHOverrides(t, f)
	installEpicSubIssueLinkFailure(t, f)
	writeUpkeepEpic(t, f)

	out, err := runUpkeepTicket(f, 1, epicAnswer)
	if shellStatus(err) != 1 || !strings.Contains(string(out), "- A") {
		t.Fatalf("failed sub-issue link did not leave resumable work: exit=%d output=%s", shellStatus(err), out)
	}
	made, readErr := os.ReadFile(filepath.Join(f.hub, "made"))
	if readErr != nil || strings.TrimSpace(string(made)) != "title=A" {
		t.Fatalf("link failure duplicated or skipped issue creation: %q err=%v", made, readErr)
	}

	if err := os.Remove(filepath.Join(f.hub, "fail-sub-issue-link")); err != nil {
		t.Fatal(err)
	}
	out, err = runUpkeepTicket(f, 1, `echo should-not-run >result`)
	if err != nil {
		t.Fatalf("split continuation exited %d: %s", shellStatus(err), out)
	}
	made, readErr = os.ReadFile(filepath.Join(f.hub, "made"))
	if readErr != nil || strings.TrimSpace(string(made)) != "title=A\ntitle=B\ntitle=C" {
		t.Fatalf("continued split duplicated or lost tasks: %q err=%v", made, readErr)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
		t.Fatal("split continuation called the writer again")
	}
	links, readErr := os.ReadFile(filepath.Join(f.hub, "links"))
	wantLinks := "api repos/{owner}/{repo}/issues/1/sub_issues -F sub_issue_id=901\napi repos/{owner}/{repo}/issues/1/sub_issues -F sub_issue_id=902\napi repos/{owner}/{repo}/issues/22/dependencies/blocked_by -F issue_id=901\napi repos/{owner}/{repo}/issues/1/sub_issues -F sub_issue_id=903\napi repos/{owner}/{repo}/issues/23/dependencies/blocked_by -F issue_id=902"
	if readErr != nil || strings.TrimSpace(string(links)) != wantLinks {
		t.Fatalf("continued split duplicated or lost dependency links: %q err=%v", links, readErr)
	}
}

func writeUpkeepEpic(t *testing.T, f *fixture) {
	t.Helper()
	writeFile(t, f.hub, "issues/1", "Epic one\n\n### The epic is done when\n- All work is complete\n", 0o644)
}

func installEpicCreateFailure(t *testing.T, f *fixture) {
	t.Helper()
	base := filepath.Join(f.hub, "gh-before-epic-fault")
	if err := os.Rename(filepath.Join(f.binDir, "gh"), base); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.hub, "fail-issue-create-at", "2\n", 0o644)
	writeFile(t, f.binDir, "gh", `#!/bin/sh
if [ "$1 $2" = "api repos/{owner}/{repo}/issues" ] && [ -f "$HUB/fail-issue-create-at" ]; then
  attempt=0
  [ ! -f "$HUB/issue-create-count" ] || attempt=$(cat "$HUB/issue-create-count")
  attempt=$((attempt + 1))
  echo "$attempt" >"$HUB/issue-create-count"
  [ "$attempt" -ne "$(cat "$HUB/fail-issue-create-at")" ] || exit 1
fi
exec "$HUB/gh-before-epic-fault" "$@"
`, 0o755)
}

func installEpicSubIssueLinkFailure(t *testing.T, f *fixture) {
	t.Helper()
	base := filepath.Join(f.hub, "gh-before-epic-link-fault")
	if err := os.Rename(filepath.Join(f.binDir, "gh"), base); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.hub, "fail-sub-issue-link", "1\n", 0o644)
	writeFile(t, f.binDir, "gh", `#!/bin/sh
if [ "$1 $2" = "api repos/{owner}/{repo}/issues/1/sub_issues" ] && [ -f "$HUB/fail-sub-issue-link" ]; then
  attempt=0
  [ ! -f "$HUB/sub-issue-link-count" ] || attempt=$(cat "$HUB/sub-issue-link-count")
  attempt=$((attempt + 1))
  echo "$attempt" >"$HUB/sub-issue-link-count"
  [ "$attempt" -ne "$(cat "$HUB/fail-sub-issue-link")" ] || exit 1
fi
exec "$HUB/gh-before-epic-link-fault" "$@"
`, 0o755)
}

const epicAnswer = `printf 'Three parts\nTask: A\n### Done when\na\nTask: B\n### Done when\nb\nTask: C\n### Done when\nc\n'`
