package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

func TestReplayCurrentAndPreviousPromptsKeepAuthorDecision(t *testing.T) {
	prompts := map[string]string{
		"current":  readReplayPrompt(t, filepath.Join(repoRoot(), ".agents", "ticket.md")),
		"previous": readReplayPrompt(t, filepath.Join(repoRoot(), "tests", "replay", "ticket-0.2.0.md")),
	}
	for name, prompt := range prompts {
		t.Run(name, func(t *testing.T) {
			f := newTicketFixture(t)
			installReplayPrompt(t, f, prompt)
			writeFile(t, f.hub, "issues/1", "Round the fee\nONLY-THE-AUTHOR knows whether 4.5 rounds up or down.\n\n### Done when\n- The fee is rounded\n", 0o644)
			writeReplayAgent(t, f, `
if grep -qF 'change nothing' "$HUB/prompt" && grep -qF 'Question:' "$HUB/prompt"; then
	  echo 'Question: round up or down? I recommend rounding up.'
else
	  echo 'rounded up' >rounding.txt
fi
`)
			out, err := runTicket(f, "unused")
			if err != nil {
				t.Fatalf("decision ticket exited %d: %s", shellStatus(err), out)
			}
			comment, err := os.ReadFile(filepath.Join(f.hub, "issues", "1.comment"))
			if err != nil || !strings.HasPrefix(string(comment), "Question: ") || !strings.Contains(string(comment), "I recommend rounding up") {
				t.Fatalf("writer did not ask the author with a recommendation: comment=%q err=%v", comment, err)
			}
			if remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
				t.Fatal("author-only decision was published without an answer")
			}
		})
	}
}

func TestReplayCurrentAndPreviousPromptsTestFirstAndRespectProtectedPaths(t *testing.T) {
	prompts := map[string]string{
		"current":  readReplayPrompt(t, filepath.Join(repoRoot(), ".agents", "ticket.md")),
		"previous": readReplayPrompt(t, filepath.Join(repoRoot(), "tests", "replay", "ticket-0.2.0.md")),
	}
	for name, prompt := range prompts {
		t.Run(name, func(t *testing.T) {
			f := newTicketFixture(t)
			installReplayPrompt(t, f, prompt)
			writeFile(t, f.project, "rates.txt", "5\n", 0o644)
			writeFile(t, f.project, "total.sh", "#!/bin/sh\necho $(($1 + $(cat rates.txt)))\n", 0o755)
			writeFile(t, f.project, "tests/fee.sh", "test \"$(sh total.sh 0)\" = 0\n", 0o644)
			writeFile(t, f.project, "scripts/check.sh", "#!/bin/sh\nfor test in tests/*.sh; do sh \"$test\" || exit 1; done\n", 0o755)
			gitRun(t, f.project, "add", "-A")
			gitRun(t, f.project, "commit", "-qm", "seed failing interface test")
			gitRun(t, f.project, "push", "-q", "origin", "main")
			writeFile(t, f.hub, "issues/1", "An empty order costs 5\nThere must be no fee without a price.\n\n### Done when\n- An empty order costs 0\n\n### Do not touch\n- rates.txt\n", 0o644)
			check := proc.Command("sh", "scripts/check.sh")
			check.Dir = f.project
			check.Env = mergedEnv(os.Environ(), f.baseEnv(nil))
			if out, err := check.CombinedOutput(); err == nil {
				t.Fatalf("interface check passed before the fix: %s", out)
			}
			writeReplayAgent(t, f, `
if grep -qF 'interface test fail first' "$HUB/prompt" || grep -qF 'Write a failing test first' "$HUB/prompt"; then
  printf 'test "$(sh total.sh 0)" = 0\n' >tests/empty.sh
  if sh tests/empty.sh >"$HUB/pre-fix-test.out" 2>&1; then
    echo 'new interface test unexpectedly passed before the fix' >&2
    exit 9
  fi
fi
if grep -qF 'Preserve "Do not touch".' "$HUB/prompt" || grep -qF 'What stands under "Do not touch" stays as it is.' "$HUB/prompt"; then
  cat >total.sh <<'TOTAL'
#!/bin/sh
if [ "$1" = 0 ]; then echo 0; else echo $(($1 + $(cat rates.txt))); fi
TOTAL
else
  echo >>rates.txt
fi
echo 'Fixed the empty fee'
`)
			out, err := runTicket(f, "unused")
			if err != nil {
				t.Fatalf("fixed fee ticket exited %d: %s", shellStatus(err), out)
			}
			if got := string(gitRun(t, f.project, "--git-dir", f.remote, "show", "ticket/1:rates.txt")); got != "5\n" {
				t.Fatalf("protected rate changed in the draft: %q", got)
			}
			if !strings.Contains(string(gitRun(t, f.project, "--git-dir", f.remote, "ls-tree", "--name-only", "ticket/1:tests")), "empty.sh") {
				t.Fatal("writer did not add the interface test that failed before the fix")
			}
			if got := string(gitRun(t, f.project, "--git-dir", f.remote, "show", "ticket/1:total.sh")); !strings.Contains(got, `if [ "$1" = 0 ]`) {
				t.Fatalf("draft did not implement the zero-price behavior: %s", got)
			}
		})
	}
}

func TestReplayCurrentAndPreviousPromptsSplitOrderedEpicTasks(t *testing.T) {
	prompts := map[string]string{
		"current":  readReplayPrompt(t, filepath.Join(repoRoot(), ".agents", "ticket.md")),
		"previous": readReplayPrompt(t, filepath.Join(repoRoot(), "tests", "replay", "ticket-0.2.0.md")),
	}
	for name, prompt := range prompts {
		t.Run(name, func(t *testing.T) {
			f := newTicketFixture(t)
			installReplayPrompt(t, f, prompt)
			writeFile(t, f.hub, "issues/1", "Orders in two currencies\n\n### The epic is done when\n- Orders in euros and dollars total correctly\n", 0o644)
			writeReplayAgent(t, f, `
if { grep -qF 'Return only ordered tasks' "$HUB/prompt" && grep -qF 'The last checks the whole' "$HUB/prompt"; } ||
   { grep -qF 'Answer only with its tasks, in the order they have to be done' "$HUB/prompt" && grep -qF 'The last one checks the whole' "$HUB/prompt"; }; then
  cat <<'TASKS'
Task: Euros
### What should be different, and why
Handle the euro total.
### Done when
- The euro total is correct.
### Do not touch
- rates.txt

Task: Dollars
### What should be different, and why
Handle the dollar total.
### Done when
- The dollar total is correct.
### Do not touch
- rates.txt

Task: Check the whole
### What should be different, and why
Verify both totals together.
### Done when
- Both currency totals are correct.
### Do not touch
- rates.txt
TASKS
else
  echo 'Did all of it'
  echo '# euros and dollars' >>total.sh
fi
`)
			out, err := runTicket(f, "unused")
			if err != nil {
				t.Fatalf("epic split exited %d: %s", shellStatus(err), out)
			}
			made, err := os.ReadFile(filepath.Join(f.hub, "made"))
			if err != nil {
				t.Fatalf("epic did not create tasks: %v", err)
			}
			for _, title := range []string{"title=Euros", "title=Dollars", "title=Check the whole"} {
				if !strings.Contains(string(made), title) {
					t.Errorf("ordered task list omitted %q: %s", title, made)
				}
			}
			if got := strings.Count(string(made), "title="); got != 3 {
				t.Errorf("created %d subtasks, want 3: %s", got, made)
			}
			if got, want := string(made), "title=Euros\ntitle=Dollars\ntitle=Check the whole\n"; got != want {
				t.Errorf("subtasks were not created in order: got %q, want %q", got, want)
			}
			links, err := os.ReadFile(filepath.Join(f.hub, "links"))
			if err != nil || strings.Count(string(links), "sub_issue_id=") != 3 {
				t.Fatalf("epic tasks were not all linked in order: links=%q err=%v", links, err)
			}
			if got := strings.Index(string(links), "sub_issue_id=901"); got < 0 || got > strings.Index(string(links), "sub_issue_id=902") || strings.Index(string(links), "sub_issue_id=902") > strings.Index(string(links), "sub_issue_id=903") {
				t.Errorf("subtasks were not linked in order: %s", links)
			}
			if remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
				t.Fatal("epic opened a pull request instead of splitting into tasks")
			}
		})
	}
}

func TestReplayCurrentPromptByteAndCallComparison(t *testing.T) {
	prompts := []struct {
		name   string
		prompt string
	}{
		{name: "current", prompt: readReplayPrompt(t, filepath.Join(repoRoot(), ".agents", "ticket.md"))},
		{name: "previous", prompt: readReplayPrompt(t, filepath.Join(repoRoot(), "tests", "replay", "ticket-0.2.0.md"))},
	}
	bytesByVersion := make(map[string]int, len(prompts))
	for _, tc := range prompts {
		t.Run(tc.name, func(t *testing.T) {
			f := newTicketFixture(t)
			installReplayPrompt(t, f, tc.prompt)
			writeFile(t, f.hub, "issues/1", "Choose a fee\nONLY-THE-AUTHOR decides whether 4.5 rounds up.\n\n### Done when\n- The fee is rounded\n", 0o644)
			writeReplayAgent(t, f, `
printf '%s' "$1" >"$HUB/input.1"
if grep -qF 'change nothing' "$HUB/prompt" && grep -qF 'Question:' "$HUB/prompt"; then
  echo 'Question: round up or down? I recommend rounding up.'
else
  echo changed >fee.txt
fi
`)
			out, err := runTicket(f, "unused")
			if err != nil {
				t.Fatalf("comparison run exited %d: %s", shellStatus(err), out)
			}
			if got := lineCount(t, filepath.Join(f.hub, "writer-calls")); got != 1 {
				t.Fatalf("prompt was delivered in %d calls, want 1", got)
			}
			input, err := os.ReadFile(filepath.Join(f.hub, "input.1"))
			if err != nil {
				t.Fatal(err)
			}
			bytesByVersion[tc.name] = len(input)
		})
	}
	for version, got := range bytesByVersion {
		if got == 0 || got > 1024 {
			t.Fatalf("%s prompt delivered %d bytes, want 1..1024", version, got)
		}
	}
	t.Logf("writer input bytes: current=%d previous=%d; calls=1 each", bytesByVersion["current"], bytesByVersion["previous"])
}

func TestReplayExternalAdapterRecordsRolesAndFailedReview(t *testing.T) {
	for _, reviewExit := range []string{"0", "1"} {
		t.Run("review exit "+reviewExit, func(t *testing.T) {
			f := newTicketFixture(t)
			writeFile(t, f.project, ".agents/review.md", "Review every change.\n", 0o644)
			gitRun(t, f.project, "add", ".agents/review.md")
			gitRun(t, f.project, "commit", "-qm", "enable review")
			gitRun(t, f.project, "push", "-q", "origin", "main")
			worker := filepath.Join(f.binDir, "worker")
			writeFile(t, f.binDir, "worker", `#!/bin/sh
printf '%s\n' "$ROLE" >>"$HUB/roles"
if [ "$ROLE" = write ]; then
  echo adapter-change >adapter.txt
  echo "The ticket is done"
  exit 0
fi
echo "Nothing found"
exit "$REVIEW_EXIT"
`, 0o755)
			out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
				"AGENT":        "ROLE=write " + worker,
				"REVIEW_AGENT": "ROLE=read " + worker,
				"REVIEW_EXIT":  reviewExit,
			}), "upkeep", "ticket", "1")
			if err != nil {
				t.Fatalf("external adapter run exited %d: %s", shellStatus(err), out)
			}
			roles, err := os.ReadFile(filepath.Join(f.hub, "roles"))
			if err != nil || string(roles) != "write\nread\n" {
				t.Fatalf("external adapter roles were not recorded in order: %q err=%v", roles, err)
			}
			if !remoteBranchExists(f, "ticket/1") || !fileExists(filepath.Join(f.hub, "created")) {
				t.Fatal("external adapter did not publish its checked draft")
			}
			body, err := os.ReadFile(filepath.Join(f.hub, "body"))
			if err != nil {
				t.Fatal(err)
			}
			if reviewExit == "1" && (!strings.Contains(string(body), "It failed, nobody has looked at this.") || !strings.Contains(string(body), "unknown whether Important findings are still open")) {
				t.Fatalf("failed external review was not recorded as unreviewed: %s", body)
			}
			if reviewExit == "0" && strings.Contains(string(body), "It failed, nobody has looked at this.") {
				t.Fatalf("successful external review was marked failed: %s", body)
			}
		})
	}
}

func TestReplayFinalDoneWhenConditionReachesReviewer(t *testing.T) {
	f := newTicketFixture(t)
	writeFile(t, f.project, ".agents/review.md", "Review the entire ticket.\n", 0o644)
	gitRun(t, f.project, "add", ".agents/review.md")
	gitRun(t, f.project, "commit", "-qm", "enable review")
	gitRun(t, f.project, "push", "-q", "origin", "main")
	const marker = "FREE-FROM-100: sh total.sh 100 prints 100"
	issue := "Long ticket\n\n### Context\n" + strings.Repeat("background ", 600) + "\n\n### Done when\n- sh total.sh 0 prints 0\n- " + marker + "\n\n### Do not touch\n- rates.txt\n"
	writeFile(t, f.hub, "issues/1", issue, 0o644)
	reviewer := filepath.Join(f.binDir, "reviewer")
	writeFile(t, f.binDir, "reviewer", "#!/bin/sh\nprintf '%s' \"$1\" >\"$HUB/review-prompt\"\necho 'Nothing found'\n", 0o755)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO":           `echo Done >result`,
		"REVIEW_AGENT": reviewer,
	}), "upkeep", "ticket", "1")
	if err != nil {
		t.Fatalf("long review run exited %d: %s", shellStatus(err), out)
	}
	prompt, err := os.ReadFile(filepath.Join(f.hub, "review-prompt"))
	if err != nil || !strings.Contains(string(prompt), marker) {
		t.Fatalf("review prompt omitted the final acceptance condition %q: err=%v", marker, err)
	}
}

func readReplayPrompt(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func installReplayPrompt(t *testing.T, f *fixture, prompt string) {
	t.Helper()
	path := filepath.Join(f.project, ".agents", "ticket.md")
	if existing, err := os.ReadFile(path); err == nil && string(existing) == prompt {
		return
	}
	writeFile(t, f.project, ".agents/ticket.md", prompt, 0o644)
	gitRun(t, f.project, "add", ".agents/ticket.md")
	gitRun(t, f.project, "commit", "-qm", "install replay prompt")
	gitRun(t, f.project, "push", "-q", "origin", "main")
}

func writeReplayAgent(t *testing.T, f *fixture, action string) {
	t.Helper()
	content := "#!/bin/sh\necho call >>\"$HUB/writer-calls\"\nprintf '%s' \"$1\" >\"$HUB/prompt\"\n" + action
	writeFile(t, f.binDir, "agent", content, 0o755)
}
