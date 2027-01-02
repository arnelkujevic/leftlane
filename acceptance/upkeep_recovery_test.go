package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestUpkeepRecoversWriterAfterSIGKILL(t *testing.T) {
	f := newTicketFixture(t)
	cmd, outputFile := startInterruptedTicket(t, f)
	writerPID := waitForInterruptedWriter(t, f, cmd, outputFile)
	_ = syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)
	_ = syscall.Kill(writerPID, syscall.SIGKILL)
	if err := cmd.Wait(); err == nil {
		t.Fatal("SIGKILL interruption exited successfully")
	}
	_ = outputFile.Close()

	receipt := filepath.Join(f.project, ".git", "upkeep-wip-1")
	state, readErr := os.ReadFile(receipt)
	work := filepath.Join(f.project, ".git", "upkeep-work-1")
	if readErr != nil || !strings.Contains(string(state), "stage=running") || !fileExists(filepath.Join(work, "interrupted.txt")) {
		t.Fatalf("SIGKILL did not leave resumable work: receipt=%q err=%v", state, readErr)
	}
	if remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("SIGKILL work was published before recovery")
	}

	out, err := runTicket(f, `test -f interrupted.txt && echo resumed >after.txt; echo "Recovered after SIGKILL"`)
	if err != nil || !strings.Contains(string(out), "resuming recovery: ticket=1 stage=running") {
		t.Fatalf("SIGKILL recovery exited %d: %s", shellStatus(err), out)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.remote, "show", "ticket/1:interrupted.txt"))); got != "saved" {
		t.Fatalf("recovered writer change is missing: %q", got)
	}
	if fileExists(receipt) || fileExists(receipt+".d") || fileExists(work) {
		t.Fatal("successful SIGKILL recovery left recovery state behind")
	}
}

func TestUpkeepRecoveryRefusesSecretNamedArchivePath(t *testing.T) {
	f := failedWriterRecoveryFixture(t)
	archive := filepath.Join(f.project, ".git", "upkeep-wip-1.d")
	list := filepath.Join(archive, "untracked.list")
	file, err := os.OpenFile(list, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte(".env\x00")); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	out, runErr := runTicket(f, `echo should-not-run >result`)
	if shellStatus(runErr) != 1 || !strings.Contains(string(out), "refused secret-named file in recovery: .env") {
		t.Fatalf("secret-named recovery path exited %d: %s", shellStatus(runErr), out)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 || !fileExists(archive) || fileExists(filepath.Join(f.project, ".git", "upkeep-work-1")) {
		t.Fatal("secret-named recovery path started another writer or changed recovery state")
	}
}

func TestUpkeepRecoveryRefusesChangedBase(t *testing.T) {
	f := failedWriterRecoveryFixture(t)
	gitRun(t, f.project, "commit", "--allow-empty", "-m", "move main")
	gitRun(t, f.project, "push", "origin", "main")

	out, err := runTicket(f, `echo should-not-run >result`)
	if shellStatus(err) != 2 || !strings.Contains(string(out), "base changed") {
		t.Fatalf("changed recovery base exited %d: %s", shellStatus(err), out)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 || !fileExists(filepath.Join(f.project, ".git", "upkeep-wip-1")) || !fileExists(filepath.Join(f.project, ".git", "upkeep-wip-1.d")) {
		t.Fatal("changed base started a writer or discarded recovery state")
	}
}

func TestUpkeepRecoveryRespectsStrictPathExclusion(t *testing.T) {
	f := failedWriterRecoveryFixture(t)
	writeFile(t, f.hub, "issues/1", "Ticket one\nRecover local work\n\n### Do not touch\n- `started.txt`\n", 0o644)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO":           `echo should-not-run >result`,
		"STRICT_PATHS": "1",
	}), "upkeep", "ticket", "1")
	if shellStatus(err) != 1 || !strings.Contains(string(out), "Refused") || !strings.Contains(string(out), "started.txt") {
		t.Fatalf("strict recovery exclusion exited %d: %s", shellStatus(err), out)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 || !fileExists(filepath.Join(f.project, ".git", "upkeep-wip-1.d")) || fileExists(filepath.Join(f.project, ".git", "upkeep-work-1")) {
		t.Fatal("strict recovery exclusion started a writer or discarded recovery state")
	}
}

func TestUpkeepRecoveryStopsWhenAgentBudgetIsSpent(t *testing.T) {
	f := failedWriterRecoveryFixture(t)
	receipt := filepath.Join(f.project, ".git", "upkeep-wip-1")
	state, err := os.ReadFile(receipt)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(state), "\n")
	found := false
	for i, line := range lines {
		if strings.HasPrefix(line, "spent_ms=") {
			lines[i] = "spent_ms=10000"
			found = true
		}
	}
	if !found {
		t.Fatalf("recovery receipt has no spent_ms field: %q", state)
	}
	if err := os.WriteFile(receipt, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}

	out, runErr := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"AGENT_BUDGET_SECONDS": "10",
		"DO":                   `echo should-not-run >result`,
	}), "upkeep", "ticket", "1")
	if shellStatus(runErr) != 1 || !strings.Contains(string(out), "AGENT_BUDGET_SECONDS=10) was used up") {
		t.Fatalf("spent recovery budget exited %d: %s", shellStatus(runErr), out)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 || !fileExists(receipt+".d") || fileExists(filepath.Join(f.project, ".git", "upkeep-work-1")) {
		t.Fatal("spent recovery budget started a writer or discarded recovery state")
	}
}

func failedWriterRecoveryFixture(t *testing.T) *fixture {
	t.Helper()
	f := newTicketFixture(t)
	out, err := runTicket(f, `echo recover-me >started.txt; exit 75`)
	if shellStatus(err) != 1 || !fileExists(filepath.Join(f.project, ".git", "upkeep-wip-1")) || !fileExists(filepath.Join(f.project, ".git", "upkeep-wip-1.d")) {
		t.Fatalf("failed writer did not produce recovery state: exit=%d output=%s", shellStatus(err), out)
	}
	return f
}
