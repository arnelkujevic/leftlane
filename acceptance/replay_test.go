package acceptance

import (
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
