package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpkeepOrphanedRecoveryArchiveStopsBeforeWriter(t *testing.T) {
	f := failedWriterRecoveryFixture(t)
	receipt := filepath.Join(f.project, ".git", "upkeep-wip-1")
	archive := receipt + ".d"
	if err := os.Remove(receipt); err != nil {
		t.Fatal(err)
	}

	out, err := runTicket(f, `echo should-not-run >result`)
	if shellStatus(err) != 2 || !strings.Contains(string(out), "missing receipt or archive") {
		t.Fatalf("orphaned archive exited %d: %s", shellStatus(err), out)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 || !fileExists(archive) || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("orphaned archive started a writer, deleted recovery data, or opened a draft")
	}
}

func TestUpkeepFailedRecoveryReceiptSavePreservesOriginalState(t *testing.T) {
	f := failedWriterRecoveryFixture(t)
	receipt := filepath.Join(f.project, ".git", "upkeep-wip-1")
	archive := receipt + ".d"
	saved, err := os.ReadFile(receipt)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.binDir, "mv", `#!/bin/sh
for arg do
  case "$arg" in */upkeep-wip-1) echo "disk full" >&2; exit 1 ;; esac
done
exec /bin/mv "$@"
`, 0o755)

	out, runErr := runTicket(f, `echo should-not-run >result`)
	if shellStatus(runErr) != 1 || !strings.Contains(string(out), "could not save recovery receipt") {
		t.Fatalf("failed receipt save exited %d: %s", shellStatus(runErr), out)
	}
	got, readErr := os.ReadFile(receipt)
	work := filepath.Join(f.project, ".git", "upkeep-work-1")
	if readErr != nil || string(got) != string(saved) || !fileExists(archive) || !fileExists(filepath.Join(work, "started.txt")) {
		t.Fatalf("failed receipt save lost recoverable state: receipt=%q err=%v", got, readErr)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("failed receipt save started another writer or published a draft")
	}
}

func TestUpkeepReconcilesPendingAcceptedDraftByRevision(t *testing.T) {
	f, revision, receipt := pendingDraftFixture(t)
	writePendingDraftHistory(t, f, revision)

	out, err := runTicket(f, `echo should-not-run >result`)
	if err != nil || !strings.Contains(string(out), "already published as #81") {
		t.Fatalf("published revision was not reconciled: exit=%d output=%s", shellStatus(err), out)
	}
	if fileExists(receipt) || lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("matching published revision did not clear pending state without another writer or draft")
	}
}

func TestUpkeepPendingDraftStopsWhenBranchTipChanges(t *testing.T) {
	f, revision, receipt := pendingDraftFixture(t)
	gitRun(t, f.project, "checkout", "ticket/1")
	writeFile(t, f.project, "result", "new tip\n", 0o644)
	gitRun(t, f.project, "add", "result")
	gitRun(t, f.project, "commit", "-m", "move ticket branch")
	gitRun(t, f.project, "push", "origin", "ticket/1")
	gitRun(t, f.project, "checkout", "main")

	out, err := runTicket(f, `echo should-not-run >result`)
	if shellStatus(err) != 2 || !strings.Contains(string(out), "expected "+revision) {
		t.Fatalf("changed branch tip did not stop reconciliation: exit=%d output=%s", shellStatus(err), out)
	}
	if !fileExists(receipt) || lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("changed branch tip consumed pending state, called the writer, or opened a draft")
	}
}

func TestUpkeepPendingDraftStopsWhenBranchIsMissing(t *testing.T) {
	f, _, receipt := pendingDraftFixture(t)
	gitRun(t, f.project, "push", "origin", "--delete", "ticket/1")

	out, err := runTicket(f, `echo should-not-run >result`)
	if shellStatus(err) != 2 || !strings.Contains(string(out), "found missing branch") {
		t.Fatalf("missing branch did not stop reconciliation: exit=%d output=%s", shellStatus(err), out)
	}
	if !fileExists(receipt) || lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("missing branch consumed pending state, called the writer, or opened a draft")
	}
}

func pendingDraftFixture(t *testing.T) (*fixture, string, string) {
	t.Helper()
	f := newTicketFixture(t)
	base := strings.TrimSpace(string(gitRun(t, f.project, "rev-parse", "refs/remotes/origin/main")))
	gitRun(t, f.project, "checkout", "-b", "ticket/1")
	writeFile(t, f.project, "result", "accepted revision\n", 0o644)
	gitRun(t, f.project, "add", "result")
	gitRun(t, f.project, "commit", "-m", "accepted revision")
	revision := strings.TrimSpace(string(gitRun(t, f.project, "rev-parse", "HEAD")))
	gitRun(t, f.project, "push", "origin", "ticket/1")
	gitRun(t, f.project, "checkout", "main")
	receipt := filepath.Join(f.project, ".git", "upkeep-draft-1")
	writeFile(t, filepath.Dir(receipt), filepath.Base(receipt), fmt.Sprintf("- %s %s 0\nrecovered draft body\n", revision, base), 0o600)
	return f, revision, receipt
}

func writePendingDraftHistory(t *testing.T, f *fixture, revision string) {
	t.Helper()
	history := fmt.Sprintf(`[{"head":{"ref":"ticket/1","repo":{"id":1},"sha":"%s"},"base":{"repo":{"id":1}},"number":81,"state":"open"}]`, revision)
	writeFile(t, f.hub, "history", history, 0o644)
	before := filepath.Join(f.hub, "gh-before-reconcile")
	if err := os.Rename(filepath.Join(f.binDir, "gh"), before); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.binDir, "gh", `#!/bin/sh
case "$1 $2" in
  "api repos/{owner}/{repo}/pulls"*) cat "$HUB/history" ;;
  *) exec "$HUB/gh-before-reconcile" "$@" ;;
esac
`, 0o755)
}
