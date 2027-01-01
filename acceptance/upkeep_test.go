package acceptance

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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

func TestUpkeepRefusesCorruptRecoveryReceiptBeforeWriter(t *testing.T) {
	f := newTicketFixture(t)
	out, err := runTicket(f, `echo private-work >started.txt; exit 75`)
	if shellStatus(err) != 1 {
		t.Fatalf("failed writer run exited %d: %s", shellStatus(err), out)
	}
	receipt := filepath.Join(f.project, ".git", "upkeep-wip-1")
	state, readErr := os.ReadFile(receipt)
	if readErr != nil || strings.Contains(string(state), "private-work") {
		t.Fatalf("recovery receipt missing or contains file contents: %q err=%v", state, readErr)
	}
	if err := os.WriteFile(receipt, append(state, []byte("corrupt=true\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = runTicket(f, `echo should-not-run >after.txt`)
	if shellStatus(err) != 2 || lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
		t.Fatalf("corrupt recovery state did not stop before writer: exit=%d output=%s", shellStatus(err), out)
	}
	if !fileExists(receipt+".d") || remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("corrupt recovery state was published or discarded")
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

func TestUpkeepWarnsWhenWriterChangesProtectedFileByDefault(t *testing.T) {
	f := newTicketFixture(t)
	writeFile(t, f.hub, "issues/1", "Ticket one\nChange it\n\n### Do not touch\n- README.md\n", 0o644)
	out, err := runTicket(f, `echo changed >README.md; echo Done`)
	if err != nil {
		t.Fatalf("default protected-path policy refused the draft: exit=%d output=%s", shellStatus(err), out)
	}
	body, readErr := os.ReadFile(filepath.Join(f.hub, "body"))
	if readErr != nil || !strings.Contains(string(body), "README.md") || !remoteBranchExists(f, "ticket/1") {
		t.Fatalf("protected-path change was published without a warning: body=%q err=%v", body, readErr)
	}
}

func TestUpkeepDoesNotPublishWhenSmokeTestIsRed(t *testing.T) {
	f := newTicketFixture(t)
	out, err := runTicket(f, `printf '%s\n' '#!/bin/sh' 'exit 1' >scripts/try.sh`)
	if shellStatus(err) != 1 || remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatalf("red smoke test reached publication: exit=%d output=%s", shellStatus(err), out)
	}
}

func TestUpkeepRejectsOversizedMandatoryTicketSectionsBeforeWriter(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "done when",
			body: "Ticket one\n\n### Done when\n" + strings.Repeat("d", 17000) + "\n\n### Do not touch\n- scripts/check.sh\n",
		},
		{
			name: "do not touch",
			body: "Ticket one\n\n### Done when\n- DONE_MARKER\n\n### Do not touch\n" + strings.Repeat("- scripts/", 1700) + "\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newTicketFixture(t)
			writeFile(t, f.hub, "issues/1", tc.body, 0o644)
			out, err := runTicket(f, `echo should-not-run >result`)
			if err == nil {
				t.Fatalf("oversized mandatory section reached the writer: %s", out)
			}
			if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 || remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) || fileExists(filepath.Join(f.project, ".git", "upkeep-lock-ticket-1")) {
				t.Fatal("oversized mandatory section started work or left a lock")
			}
		})
	}
}

func TestUpkeepKeepsMandatoryTicketSectionsWithinPromptBudget(t *testing.T) {
	f := newTicketFixture(t)
	body := "Ticket one\n\n### Context\n" + strings.Repeat("context ", 3000) + "\n\n### Done when\n- FIRST_ACCEPTANCE_MARKER\n- SECOND_ACCEPTANCE_MARKER\n\n### Do not touch\n- scripts/check.sh\n"
	writeFile(t, f.hub, "issues/1", body, 0o644)
	out, err := runTicket(f, `echo result >result; echo Done`)
	if err != nil {
		t.Fatalf("ticket with long context was refused: exit=%d output=%s", shellStatus(err), out)
	}
	prompt, readErr := os.ReadFile(filepath.Join(f.hub, "prompt"))
	if readErr != nil || strings.Count(string(prompt), "FIRST_ACCEPTANCE_MARKER") != 1 || strings.Count(string(prompt), "SECOND_ACCEPTANCE_MARKER") != 1 || !strings.Contains(string(prompt), "scripts/check.sh") || !strings.Contains(string(prompt), "omitted") {
		t.Fatalf("prompt lost required sections: first=%d second=%d protected=%t omitted=%t err=%v", strings.Count(string(prompt), "FIRST_ACCEPTANCE_MARKER"), strings.Count(string(prompt), "SECOND_ACCEPTANCE_MARKER"), strings.Contains(string(prompt), "scripts/check.sh"), strings.Contains(string(prompt), "omitted"), readErr)
	}
}

func TestUpkeepKeepsImportantReviewRepairInPublishedDraft(t *testing.T) {
	f := newTicketFixture(t)
	writeFile(t, f.project, ".agents/review.md", "Review the ticket change.\n", 0o644)
	gitRun(t, f.project, "add", ".agents/review.md")
	gitRun(t, f.project, "commit", "-m", "enable review")
	gitRun(t, f.project, "push", "origin", "main")
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO":     `echo initial >result; echo Done`,
		"FIX_DO": `echo fixed >reviewed.txt`,
	}), "upkeep", "ticket", "1")
	if err != nil {
		t.Fatalf("review repair did not complete: exit=%d output=%s", shellStatus(err), out)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.remote, "show", "ticket/1:reviewed.txt"))); got != "fixed" {
		t.Fatalf("kept review repair is missing from draft: %q", got)
	}
	if fileExists(filepath.Join(f.project, "reviewed.txt")) {
		t.Fatal("review repair changed the operator checkout")
	}
}

func TestUpkeepTurnsEpicAnswerIntoLinkedSubIssue(t *testing.T) {
	f := newTicketFixture(t)
	writeFile(t, f.hub, "issues/1", "Epic one\n\n### The epic is done when\n- All work is complete\n", 0o644)
	out, err := runTicket(f, "printf 'Task: First task\\n### Done when\\n- Task is done\\n'")
	if err != nil {
		t.Fatalf("epic task was not created: exit=%d output=%s", shellStatus(err), out)
	}
	made, err := os.ReadFile(filepath.Join(f.hub, "made"))
	if err != nil || !strings.Contains(string(made), "title=First task") {
		t.Fatalf("task title was not recorded: %q err=%v", made, err)
	}
	links, err := os.ReadFile(filepath.Join(f.hub, "links"))
	if err != nil || !strings.Contains(string(links), "sub_issue_id=901") {
		t.Fatalf("task was not linked to its epic: %q err=%v", links, err)
	}
	if remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		t.Fatal("epic split opened a draft instead of creating a task")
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
	writeFile(t, f.binDir, "agent", `#!/bin/sh
case "$1" in
  *"Important findings from this review"*) eval "$FIX_DO"; exit ;;
  *"git diff "*)
    if [ -e reviewed.txt ]; then echo "Nothing found"; else echo "1 finding (1 Important): rounding"; fi
    exit ;;
esac
echo call >>"$HUB/writer-calls"
echo "$1" >"$HUB/prompt"
eval "$DO"
`, 0o755)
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
  "api repos/{owner}/{repo}/issues")
    shift 2
    title=''
    body=''
    while [ "$#" -gt 0 ]; do
      case "$1" in
        -f) case "$2" in title=*) title=${2#title=} ;; esac; shift 2 ;;
        -F) case "$2" in body=@*) body=${2#body=@} ;; esac; shift 2 ;;
        *) shift ;;
      esac
    done
    count=1
    [ ! -f "$HUB/made" ] || count=$(( $(wc -l <"$HUB/made") + 1 ))
    printf 'title=%s\n' "$title" >>"$HUB/made"
    [ -z "$body" ] || cat "$body" >"$HUB/last-body"
    echo "$((20 + count)) $((900 + count))" ;;
  "api repos/{owner}/{repo}/issues/"*) echo "$*" >>"$HUB/links"; echo '0 0' ;;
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
