package acceptance

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

func TestUpkeepRunsWithoutHistoryOrAgent(t *testing.T) {
	f := newTicketFixture(t)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(nil), "upkeep", "runs")
	if err != nil || !strings.Contains(string(out), "0 runs") {
		t.Fatalf("empty run history was not reported: exit=%d output=%s", shellStatus(err), out)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 {
		t.Fatal("reading empty run history started the writer")
	}
}

func TestUpkeepDoesNotPublishWhenChecksAreSkippedOrFail(t *testing.T) {
	f := newTicketFixture(t)
	out, err := runTicket(f, `echo bad >check.fail; echo Done`)
	if shellStatus(err) != 1 || !strings.Contains(string(out), "scripts/check.sh is red") {
		t.Fatalf("red check exited %d: %s", shellStatus(err), out)
	}
	if !fileExists(filepath.Join(f.hub, "checks")) || remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("red check was skipped or a draft was published")
	}
}

func TestUpkeepDoesNotPublishSecretNamedFiles(t *testing.T) {
	for _, path := range []string{".env", "secret.pem", "config.env", "secrets.json", "SECRET.PEM"} {
		t.Run(path, func(t *testing.T) {
			f := newTicketFixture(t)
			out, err := runTicket(f, "printf key >"+path)
			if shellStatus(err) != 1 || !strings.Contains(string(out), "refused secret-named file: "+path) {
				t.Fatalf("secret path exited %d: %s", shellStatus(err), out)
			}
			if remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
				t.Fatal("secret-named file reached publication")
			}
		})
	}
}

func TestUpkeepAllowsExampleSecretNames(t *testing.T) {
	f := newTicketFixture(t)
	out, err := runTicket(f, `printf 'KEY=example\n' >.env.example; printf 'KEY=example\n' >sample.env; echo Done`)
	if err != nil {
		t.Fatalf("example secret paths were refused: exit=%d output=%s", shellStatus(err), out)
	}
	for _, path := range []string{".env.example", "sample.env"} {
		if got := strings.TrimSpace(string(gitRun(t, f.remote, "show", "ticket/1:"+path))); got != "KEY=example" {
			t.Fatalf("allowed example path %s missing from draft: %q", path, got)
		}
	}
}

func TestUpkeepAllowsDeletingPreviouslyCommittedSecretName(t *testing.T) {
	f := newTicketFixture(t)
	writeFile(t, f.project, "old.pem", "old key\n", 0o644)
	gitRun(t, f.project, "add", "old.pem")
	gitRun(t, f.project, "commit", "-m", "add old key")
	gitRun(t, f.project, "push", "origin", "main")
	out, err := runTicket(f, `git rm -q old.pem`)
	if err != nil {
		t.Fatalf("deleting a previously committed key name was refused: exit=%d output=%s", shellStatus(err), out)
	}
	if strings.Contains(string(gitRun(t, f.remote, "ls-tree", "--name-only", "ticket/1")), "old.pem") {
		t.Fatal("deleted secret-named file remained in the draft branch")
	}
}

func TestUpkeepCleanupDoesNotStartWhenDefaultBranchCheckIsRed(t *testing.T) {
	f := newTicketFixture(t)
	writeFile(t, f.hub, "main-check", "failure", 0o644)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO": `echo should-not-run >result`,
	}), "upkeep", "cleanup")
	if shellStatus(err) != 1 {
		t.Fatalf("red default check exited %d: %s", shellStatus(err), out)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 || remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("red default check started a writer or published a draft")
	}
}

func TestUpkeepDryRunDoesNotPublish(t *testing.T) {
	f := newTicketFixture(t)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO":  `echo should-not-run >result`,
		"DRY": "1",
	}), "upkeep", "cleanup")
	if err != nil {
		t.Fatalf("dry run failed: exit=%d output=%s", shellStatus(err), out)
	}
	if remoteBranchExists(f, "upkeep/cleanup") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("dry run published a draft")
	}
}

func TestUpkeepArchivesFailedWriterOutput(t *testing.T) {
	f := newTicketFixture(t)
	out, err := runTicket(f, `echo writer-failure >&2; exit 7`)
	if shellStatus(err) != 1 || remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatalf("failed writer reached publication: exit=%d output=%s", shellStatus(err), out)
	}
	archived, readErr := os.ReadFile(filepath.Join(f.project, ".git", "upkeep-last", "err"))
	if readErr != nil || !strings.Contains(string(archived), "writer-failure") {
		t.Fatalf("failed writer output was not archived: %q err=%v", archived, readErr)
	}
}

func TestUpkeepTimeoutKeepsRecoverableWorkWithoutPublishing(t *testing.T) {
	f := newTicketFixture(t)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO":    `echo timed-out >timeout.txt; sleep 10`,
		"LIMIT": "1",
	}), "upkeep", "ticket", "1")
	if shellStatus(err) != 1 || remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatalf("timed-out writer reached publication: exit=%d output=%s", shellStatus(err), out)
	}
	receipt := filepath.Join(f.project, ".git", "upkeep-wip-1")
	state, readErr := os.ReadFile(receipt)
	if readErr != nil || !strings.Contains(string(state), "stage=timeout") || !fileExists(receipt+".d") {
		t.Fatalf("timed-out writer work was not preserved: receipt=%q err=%v", state, readErr)
	}
}

func TestUpkeepRefusesProtectedWriterChangesInStrictMode(t *testing.T) {
	f := newTicketFixture(t)
	writeFile(t, f.hub, "issues/1", "Ticket one\nChange it\n\n### Do not touch\n- `scripts/check.sh`\n", 0o644)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO":           `printf '#!/bin/sh\ntrue\n' >scripts/check.sh`,
		"STRICT_PATHS": "1",
	}), "upkeep", "ticket", "1")
	if err == nil {
		t.Fatalf("strict path change passed: %s", out)
	}
	if remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("protected writer change reached publication")
	}
}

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

func startInterruptedTicket(t *testing.T, f *fixture) (*exec.Cmd, *os.File) {
	t.Helper()
	entry := shellEntryPoint(f.project)
	cmd := entry.command(context.Background(), "upkeep", "ticket", "1")
	cmd.Dir = f.project
	outputFile, err := os.Create(filepath.Join(f.root, "interrupt.out"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = outputFile, outputFile
	cmd.Env = mergedEnv(os.Environ(), f.baseEnv(map[string]string{
		"DO": `echo saved >interrupted.txt; echo $$ >"$HUB/agent.pid"; while [ ! -e "$HUB/release" ]; do :; done`,
	}))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd, outputFile
}

func waitForInterruptedWriter(t *testing.T, f *fixture, cmd *exec.Cmd, outputFile *os.File) int {
	t.Helper()
	outputPath := filepath.Join(f.root, "interrupt.out")
	pidPath := filepath.Join(f.hub, "agent.pid")
	receipt := filepath.Join(f.project, ".git", "upkeep-wip-1")
	deadline := time.Now().Add(10 * time.Second)
	for (!fileExists(pidPath) || !fileExists(receipt)) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !fileExists(pidPath) || !fileExists(receipt) {
		_ = cmd.Process.Kill()
		waitErr := cmd.Wait()
		_ = outputFile.Close()
		output, _ := os.ReadFile(outputPath)
		log, _ := os.ReadFile(filepath.Join(f.hub, "gh.log"))
		calls, _ := os.ReadFile(filepath.Join(f.hub, "writer-calls"))
		wip, _ := os.ReadFile(receipt)
		t.Fatalf("writer did not reach interruption point: wait=%v output=%s gh=%s calls=%s receipt=%s", waitErr, output, log, calls, wip)
	}
	pidRaw, err := os.ReadFile(pidPath)
	if err != nil {
		t.Fatal(err)
	}
	writerPID, err := strconv.Atoi(strings.TrimSpace(string(pidRaw)))
	if err != nil {
		t.Fatal(err)
	}
	return writerPID
}

func newTicketFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, "main")
	for _, name := range []string{"scripts", ".agents"} {
		if err := copyTree(filepath.Join(repoRoot(), name), filepath.Join(f.project, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(f.project, ".agents", "review.md")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.project, "scripts/check.sh", "#!/bin/sh\necho checked >>\"$HUB/checks\"\n[ ! -e check.fail ]\n", 0o755)
	writeFile(t, f.project, "scripts/try.sh", "#!/bin/sh\nexit 0\n", 0o755)
	writeFile(t, f.hub, "issues/1", "Ticket one\nChange it\n", 0o644)
	writeFile(t, f.hub, "issues/1.comments", "", 0o644)
	writeFile(t, f.binDir, "agent", "#!/bin/sh\necho call >>\"$HUB/writer-calls\"\necho \"$1\" >\"$HUB/prompt\"\neval \"$DO\"\n", 0o755)
	writeFile(t, f.binDir, "gh", upkeepGH, 0o755)
	f.commitAndPush(t, "base")
	gitRun(t, f.project, "remote", "set-head", "origin", "main")
	return f
}

func runTicket(f *fixture, action string) ([]byte, error) {
	return shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{"DO": action}), "upkeep", "ticket", "1")
}

func remoteBranchExists(f *fixture, branch string) bool {
	cmd := proc.Command("git", "--git-dir", f.remote, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return cmd.Run() == nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func lineCount(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return len(strings.Split(strings.TrimSpace(string(b)), "\n"))
}

const upkeepGH = `#!/bin/sh
echo "$*" >>"$GH_LOG"
case "$1 $2" in
  "api user") echo me ;;
  "api repos/"*check-runs*) cat "$HUB/main-check" 2>/dev/null || echo success ;;
  "api repos/{owner}/{repo}/issues/"*) echo '0 0' ;;
  "issue view")
    issue=$3
    case "$*" in
      *"state,author"*) echo 'OPEN me' ;;
      *"comments"*)
        [ ! -f "$HUB/issues/$issue.comment" ] || printf '"%s"\n' "$(cat "$HUB/issues/$issue.comment")"
        ;;
      *"--json title"*) head -n 1 "$HUB/issues/$issue" ;;
      *"--json body"*) tail -n +2 "$HUB/issues/$issue" ;;
      *) exit 2 ;;
    esac ;;
  "issue list") [ ! -f "$HUB/issue-list" ] || cat "$HUB/issue-list" ;;
  "issue comment") printf '%s\n' "$5" >"$HUB/issues/$3.comment" ;;
  "pr list")
    if [ "$3" = --head ]; then
      safe=$(printf '%s' "$4" | tr / -)
      [ ! -f "$HUB/open-$safe" ] || cat "$HUB/open-$safe"
    fi ;;
  "pr create")
    shift 2
    while [ "$#" -gt 0 ]; do
      case "$1" in
        --head) branch=$2; shift 2 ;;
        --title) title=$2; shift 2 ;;
        --body-file) body=$2; shift 2 ;;
        *) shift ;;
      esac
    done
    safe=$(printf '%s' "$branch" | tr / -)
    printf '%s %s\n' "$branch" "$title" >>"$HUB/drafts"
    cp "$body" "$HUB/body"
    echo https://example.invalid/pr/1 >"$HUB/created"
    echo https://example.invalid/pr/1 >"$HUB/open-$safe" ;;
  *) exit 2 ;;
esac
`
