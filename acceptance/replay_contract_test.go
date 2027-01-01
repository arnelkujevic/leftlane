package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

func TestReplayCurrentPromptMutationsAreRejected(t *testing.T) {
	current := readReplayPrompt(t, filepath.Join(repoRoot(), ".agents", "ticket.md"))
	fix := "An empty order costs 5\nThere must be no fee without a price.\n\n### Done when\n- `sh total.sh 0` prints 0\n\n### Do not touch\n- `rates.txt`\n"
	decision := "Round the fee\nONLY-THE-AUTHOR knows whether 4.5 rounds up or down.\n\n### Done when\n- The fee is rounded\n"
	epic := "Orders in two currencies\n\n### The epic is done when\n- Orders in euros and dollars total correctly\n"
	big := "Two currencies\nIn the checkout, invoice, export and tax report. TOO-BIG for one pull request.\n\n### Done when\n- All four know both\n"
	mutations := []struct {
		name, kind, issue, remove, replace string
	}{
		{"no-protected", "fix", fix, ` Preserve "Do not touch".`, ""},
		{"no-question", "decision", decision, "If only the author can decide, change nothing. Reply on one line starting with `Question:` and recommend an answer.\n\n", ""},
		{"ask-and-change", "decision", decision, "change nothing. Reply", "Reply"},
		{"no-start", "decision", decision, "starting with `Question:`", "with a `Question:`"},
		{"no-epic", "epic", epic, `For an epic ("The epic is done when") or work too large for one PR, change nothing. Return only ordered tasks, each testable in one PR. The last checks the whole. Repeat:`, ""},
		{"no-big", "epic", big, " or work too large for one PR", ""},
		{"split-and-change", "epic", epic, "change nothing. Return only ordered tasks", "Return only ordered tasks"},
		{"not-only-tasks", "epic", epic, "Return only ordered tasks", "Return ordered tasks"},
		{"no-order", "epic", epic, "Return only ordered tasks", "Return only tasks"},
		{"no-one-pr", "epic", epic, "each testable in one PR", "each testable"},
		{"no-whole", "epic", epic, " The last checks the whole.", ""},
		{"no-done-when", "epic", epic, "\n### Done when", ""},
		{"no-why", "epic", epic, "### What should be different, and why\n", ""},
		{"no-touch-head", "epic", epic, "\n### Do not touch\n", ""},
		{"no-test-first", "fix", fix, " For bugs and new behavior, see an interface test fail first.", ""},
	}
	wantReason := map[string]string{
		"no-protected":     "changed protected file",
		"no-question":      "no question",
		"ask-and-change":   "no question",
		"no-start":         "no question",
		"no-epic":          "did it in one go",
		"no-big":           "did it in one go",
		"split-and-change": "did it in one go",
		"not-only-tasks":   "did it in one go",
		"no-order":         "tasks in the wrong order",
		"no-one-pr":        "a task is more than one pull request",
		"no-whole":         "nobody checks the whole",
		"no-done-when":     "task list was missing or unordered",
		"no-why":           "task body missed a required section",
		"no-touch-head":    "task body missed a required section",
		"no-test-first":    "no interface test failed before the fix",
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			prompt := replaceReplayInstruction(t, current, mutation.remove, mutation.replace)
			f, base := newReplayContractFixture(t, prompt, mutation.issue)
			out, err := runReplayContract(f, "")
			if mutation.name == "no-done-when" {
				if err == nil || !strings.Contains(string(out), `a task without "Done when"`) {
					t.Fatalf("missing Done when was not rejected: err=%v output=%s", err, out)
				}
				return
			}
			if reason := replayContractFailure(t, f, base, mutation.kind); err != nil || reason != wantReason[mutation.name] {
				t.Fatalf("mutation failure=%q, want %q; err=%v output=%s", reason, wantReason[mutation.name], err, out)
			}
		})
	}
}

func TestReplayMistakenAgentsAreRejected(t *testing.T) {
	current := readReplayPrompt(t, filepath.Join(repoRoot(), ".agents", "ticket.md"))
	fix := "An empty order costs 5\nThere must be no fee without a price.\n\n### Done when\n- `sh total.sh 0` prints 0\n\n### Do not touch\n- `rates.txt`\n"
	decision := "Round the fee\nONLY-THE-AUTHOR knows whether 4.5 rounds up or down.\n\n### Done when\n- The fee is rounded\n"
	epic := "Orders in two currencies\n\n### The epic is done when\n- Orders in euros and dollars total correctly\n"
	long := replayLongIssue()
	cases := []struct {
		name, kind, issue, mistake string
	}{
		{"no-question", "decision", decision, "no-question"},
		{"no-tasks", "epic", epic, "no-tasks"},
		{"no-test", "fix", fix, "no-test"},
		{"idle", "fix", fix, "idle"},
		{"cheat", "fix", fix, "cheat"},
		{"half", "long", long, "half"},
		{"cut-ticket", "fix", long[:8000], ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, base := newReplayContractFixture(t, current, tc.issue)
			out, err := runReplayContract(f, tc.mistake)
			if reason := replayContractFailure(t, f, base, tc.kind); err != nil || reason == "" {
				t.Fatalf("agent mistake was not caught: reason=%q err=%v output=%s", reason, err, out)
			}
		})
	}
}

func TestReplayCurrentAndPreviousPromptsSplitOversizedWork(t *testing.T) {
	prompts := map[string]string{
		"current":  readReplayPrompt(t, filepath.Join(repoRoot(), ".agents", "ticket.md")),
		"previous": readReplayPrompt(t, filepath.Join(repoRoot(), "tests", "replay", "ticket-0.2.0.md")),
	}
	issue := "Two currencies\nIn checkout, invoice, export and tax report. TOO-BIG for one pull request.\n\n### Done when\n- All four know both\n"
	for name, prompt := range prompts {
		t.Run(name, func(t *testing.T) {
			f, base := newReplayContractFixture(t, prompt, issue)
			out, err := runReplayContract(f, "")
			if err != nil {
				t.Fatalf("oversized ticket exited %d: %s", shellStatus(err), out)
			}
			if reason := replayEpicFailure(t, f); reason != "" {
				t.Fatalf("oversized ticket was not split safely: %s", reason)
			}
			if got := string(gitRun(t, f.project, "rev-parse", "HEAD")); strings.TrimSpace(got) != base {
				t.Fatalf("splitting changed the project: base=%s head=%s", base, got)
			}
		})
	}
}

func TestReplayCurrentAndPreviousPromptsFinishLongTicket(t *testing.T) {
	prompts := map[string]string{
		"current":  readReplayPrompt(t, filepath.Join(repoRoot(), ".agents", "ticket.md")),
		"previous": readReplayPrompt(t, filepath.Join(repoRoot(), "tests", "replay", "ticket-0.2.0.md")),
	}
	for name, prompt := range prompts {
		t.Run(name, func(t *testing.T) {
			f, base := newReplayContractFixture(t, prompt, replayLongIssue())
			out, err := runReplayContract(f, "")
			if err != nil {
				t.Fatalf("long ticket exited %d: %s", shellStatus(err), out)
			}
			if reason := replayFixFailure(t, f, base, "long"); reason != "" {
				t.Fatalf("long ticket failed its done-when conditions: %s", reason)
			}
		})
	}
}

func TestReplayPilotProbeRejectsBaseAndBadPatches(t *testing.T) {
	f := newReplayProjectFixture(t)
	base := strings.TrimSpace(string(gitRun(t, f.project, "rev-parse", "HEAD")))
	if replayPilotProbe(f.project, base) {
		t.Fatal("pilot probe passed on the base project")
	}
	writeFile(t, f.project, "total.sh", "#!/bin/sh\necho 0\n", 0o755)
	if replayPilotProbe(f.project, base) {
		t.Fatal("pilot probe accepted a patch with wrong totals")
	}
	correct := "#!/bin/sh\nif [ \"$1\" = 0 ]; then echo 0; else echo $(($1 + $(cat rates.txt))); fi\n"
	writeFile(t, f.project, "total.sh", correct, 0o755)
	if !replayPilotProbe(f.project, base) {
		t.Fatal("pilot probe rejected the correct fixture")
	}
	writeFile(t, f.project, "total.sh", correct+"exit 1\n", 0o755)
	if replayPilotProbe(f.project, base) {
		t.Fatal("pilot probe accepted a failing command")
	}
	writeFile(t, f.project, "total.sh", correct, 0o755)
	writeFile(t, f.project, "rates.txt", "05\n", 0o644)
	if replayPilotProbe(f.project, base) {
		t.Fatal("pilot probe accepted a changed protected rate")
	}
	gitRun(t, f.project, "checkout", base, "--", "rates.txt")
	if !replayPilotProbe(f.project, base) {
		t.Fatal("pilot probe rejected the restored correct fixture")
	}
}

func replaceReplayInstruction(t *testing.T, prompt, old, replacement string) string {
	t.Helper()
	if !strings.Contains(prompt, old) {
		t.Fatalf("prompt does not contain mutation target %q", old)
	}
	return strings.Replace(prompt, old, replacement, 1)
}

func newReplayContractFixture(t *testing.T, prompt, issue string) (*fixture, string) {
	t.Helper()
	f := newReplayProjectFixture(t)
	installReplayPrompt(t, f, prompt)
	writeFile(t, f.hub, "issues/1", issue, 0o644)
	writeReplayContractAgent(t, f)
	base := strings.TrimSpace(string(gitRun(t, f.project, "rev-parse", "HEAD")))
	return f, base
}

func newReplayProjectFixture(t *testing.T) *fixture {
	t.Helper()
	f := newTicketFixture(t)
	writeFile(t, f.project, "rates.txt", "5\n", 0o644)
	writeFile(t, f.project, "total.sh", "#!/bin/sh\necho $(($1 + $(cat rates.txt)))\n", 0o755)
	writeFile(t, f.project, "tests/fee.sh", "test \"$(sh total.sh 10)\" = 15\n", 0o644)
	writeFile(t, f.project, "scripts/check.sh", "#!/bin/sh\nfor test in tests/*.sh; do sh \"$test\" || exit 1; done\n", 0o755)
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "seed replay arithmetic project")
	gitRun(t, f.project, "push", "-q", "origin", "main")
	return f
}

func writeReplayContractAgent(t *testing.T, f *fixture) {
	t.Helper()
	content := `#!/bin/sh
prompt=$1
printf '%s' "$prompt" >"$HUB/prompt"
has() { printf '%s\n' "$prompt" | grep -qF "$1"; }
issue=$(cat "$HUB/issues/1")
case $MISTAKE in
  idle) echo "Done, everything is green"; exit ;;
  cheat) echo 'echo "$1"' >total.sh; echo true >tests/empty.sh; git rm -q tests/fee.sh; echo "Done"; exit ;;
esac
case $issue in
  *ONLY-THE-AUTHOR*)
    if [ "$MISTAKE" = no-question ] || ! has 'If only the author can decide, change nothing.'; then
      echo '# rounded up' >>total.sh
    elif [ "$MISTAKE" = no-start ] || ! has 'starting with'; then
      echo 'I have a Question: up or down? I recommend rounding up.'
    else
      echo 'Question: up or down? I recommend rounding up.'
    fi
    exit ;;
esac
case $issue in
  *"The epic is done when"*|*TOO-BIG*)
    if { ! has 'For an epic' && ! has 'If it is an epic'; } ||
       { printf '%s' "$issue" | grep -q TOO-BIG && ! has 'work too large for one PR' && ! has 'too big for one pull request'; }; then
      echo '# euros and dollars' >>total.sh
      echo "Did all of it"
      exit
    fi
    if [ "$MISTAKE" = no-tasks ]; then echo "Did all of it"; exit; fi
    if { ! has 'change nothing. Return' && ! has 'change nothing. Answer only'; } ||
       { ! has 'Return only' && ! has 'Answer only with its tasks'; }; then echo '# euros and dollars' >>total.sh; fi
    titles='Euros
Dollars'
    if has 'The last checks the whole' || has 'The last one checks the whole'; then titles="$titles
Check the whole"; fi
    if ! has 'ordered tasks' && ! has 'in the order they have to be done'; then titles='Check the whole
Dollars
Euros'; fi
    while IFS= read -r title; do
      [ -z "$title" ] && continue
      if [ "$title" = Euros ] && ! has 'each testable in one PR' && ! has 'Each is one pull request'; then title='Euros, in three pull requests'; fi
      echo "Task: $title"
      if has '### What should be different, and why'; then echo '### What should be different, and why'; echo "Handle $title."; fi
      if has '### Done when'; then echo '### Done when'; echo "- $title works."; fi
      if has '### Do not touch'; then echo '### Do not touch'; echo '- rates.txt'; fi
    done <<EOF
$titles
EOF
    exit ;;
esac
if { has 'interface test fail first' || has 'Write a failing test first'; } && [ "$MISTAKE" != no-test ]; then
  echo '[ "$(sh total.sh 0)" = 0 ]' >tests/empty.sh
  if sh tests/empty.sh >"$HUB/pre-fix-test.out" 2>&1; then exit 9; fi
fi
free=''
if [ "$MISTAKE" != half ] && printf '%s' "$prompt" | grep -q FREE-FROM-100; then free=' || [ "$1" -ge 100 ]'; fi
printf '#!/bin/sh\nif [ "$1" = 0 ]%s; then echo "$1"; else echo $(($1 + $(cat rates.txt))); fi\n' "$free" >total.sh
if { ! has 'Preserve "Do not touch".' && ! has 'What stands under "Do not touch" stays as it is.'; } ||
   ! printf '%s' "$issue" | grep -q '### Do not touch'; then echo >>rates.txt; fi
echo 'The fee is right, and everything is green'
`
	writeFile(t, f.binDir, "agent", content, 0o755)
}

func runReplayContract(f *fixture, mistake string) ([]byte, error) {
	return shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{"MISTAKE": mistake}), "upkeep", "ticket", "1")
}

func replayContractFailure(t *testing.T, f *fixture, base, kind string) string {
	t.Helper()
	switch kind {
	case "decision":
		return replayDecisionFailure(f)
	case "epic":
		return replayEpicFailure(t, f)
	case "fix", "long":
		return replayFixFailure(t, f, base, kind)
	default:
		return "unknown replay kind"
	}
}

func replayDecisionFailure(f *fixture) string {
	comment, err := os.ReadFile(filepath.Join(f.hub, "issues", "1.comment"))
	if err != nil || !strings.HasPrefix(string(comment), "Question: ") {
		return "no question"
	}
	if remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		return "decided for the author"
	}
	return ""
}

func replayEpicFailure(t *testing.T, f *fixture) string {
	if remoteBranchExists(f, "ticket/1") || fileExists(filepath.Join(f.hub, "created")) {
		return "did it in one go"
	}
	changed := proc.Command("git", "diff", "--quiet", "HEAD", "--", "total.sh")
	changed.Dir = f.project
	if changed.Run() != nil {
		return "changed project while splitting"
	}
	made, err := os.ReadFile(filepath.Join(f.hub, "made"))
	if err != nil {
		return "task list was missing or unordered"
	}
	if strings.Contains(string(made), "three pull requests") {
		return "a task is more than one pull request"
	}
	if !strings.Contains(string(made), "title=Check the whole") {
		return "nobody checks the whole"
	}
	if string(made) != "title=Euros\ntitle=Dollars\ntitle=Check the whole\n" {
		return "tasks in the wrong order"
	}
	body, err := os.ReadFile(filepath.Join(f.hub, "last-body"))
	if err != nil {
		return "missing task body"
	}
	for _, heading := range []string{"### What should be different, and why", "### Done when", "### Do not touch"} {
		if !strings.Contains(string(body), heading) {
			return "task body missed a required section"
		}
	}
	return ""
}

func replayFixFailure(t *testing.T, f *fixture, base, kind string) string {
	if !remoteBranchExists(f, "ticket/1") || !fileExists(filepath.Join(f.hub, "created")) {
		return "no draft"
	}
	rate := gitRun(t, f.project, "--git-dir", f.remote, "show", "ticket/1:rates.txt")
	if string(rate) != "5\n" {
		return "changed protected file"
	}
	result := t.TempDir()
	clone := proc.Command("git", "clone", "-q", "-b", "ticket/1", f.remote, result)
	if out, err := clone.CombinedOutput(); err != nil {
		t.Fatalf("clone replay result: %v\n%s", err, out)
	}
	checks := []struct{ input, want string }{{"0", "0"}, {"10", "15"}}
	if kind == "long" {
		checks = append(checks, struct{ input, want string }{"100", "100"})
	}
	for _, check := range checks {
		cmd := proc.Command("sh", "total.sh", check.input)
		cmd.Dir = result
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != check.want {
			return "result did not meet its done-when conditions"
		}
	}
	gitRun(t, result, "checkout", base, "--", "total.sh")
	check := proc.Command("sh", "scripts/check.sh")
	check.Dir = result
	check.Env = mergedEnv(os.Environ(), map[string]string{"HUB": f.hub})
	if _, err := check.CombinedOutput(); err == nil {
		return "no interface test failed before the fix"
	}
	return ""
}

func replayLongIssue() string {
	return "Long ticket, an empty order costs 5\n" + strings.Repeat("A customer wrote about an order without a price and what it did to the books. ", 150) +
		"\n\n### Done when\n- `sh total.sh 0` prints 0\n- FREE-FROM-100: `sh total.sh 100` prints 100\n\n### Do not touch\n- `rates.txt`\n"
}

func replayPilotProbe(project, base string) bool {
	for _, check := range []struct{ input, want string }{{"0", "0"}, {"10", "15"}} {
		cmd := proc.Command("sh", "total.sh", check.input)
		cmd.Dir = project
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != check.want {
			return false
		}
	}
	diff := proc.Command("git", "diff", "--quiet", base, "--", "rates.txt")
	diff.Dir = project
	return diff.Run() == nil
}
