//go:build unix

package runner

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseBudgetAndDefaultOrder(t *testing.T) {
	for raw, want := range map[string]int{"": 0, "1": 1, "0060": 60, "5400": 5400} {
		if got, err := ParseBudget(raw); err != nil || got != want {
			t.Fatalf("ParseBudget(%q) = %d, %v; want %d", raw, got, err, want)
		}
	}
	for _, bad := range []string{"0", "000", "-5", "abc", "1000000000"} {
		if _, err := ParseBudget(bad); err == nil {
			t.Fatalf("ParseBudget(%q) expected error", bad)
		}
	}

	tmp := t.TempDir()
	for _, name := range []string{"gemini", "codex", "claude"} {
		p := filepath.Join(tmp, name)
		_ = os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755)
	}
	// claude beats codex beats gemini
	if cmd, ok := ResolveDefaultAgent([]string{"PATH=" + tmp}); !ok || !strings.HasPrefix(cmd, "claude ") {
		t.Fatalf("expected claude first, got %q (%v)", cmd, ok)
	}
	_ = os.Remove(filepath.Join(tmp, "claude"))
	if cmd, ok := ResolveDefaultAgent([]string{"PATH=" + tmp}); !ok || !strings.HasPrefix(cmd, "codex ") {
		t.Fatalf("expected codex second, got %q (%v)", cmd, ok)
	}
	_ = os.Remove(filepath.Join(tmp, "codex"))
	if cmd, ok := ResolveDefaultAgent([]string{"PATH=" + tmp}); !ok || !strings.HasPrefix(cmd, "gemini ") {
		t.Fatalf("expected gemini third, got %q (%v)", cmd, ok)
	}
	_ = os.Remove(filepath.Join(tmp, "gemini"))
	if _, ok := ResolveDefaultAgent([]string{"PATH=" + tmp}); ok {
		t.Fatal("expected no default agent in empty PATH")
	}
}

func TestLauncherExit125AndBlankReviewNegativeCases(t *testing.T) {
	// Preserves d81cd1b: launcher exit 125 must NOT be reported as budget exhaustion.
	tmp := t.TempDir()
	exit125 := filepath.Join(tmp, "exit125.sh")
	_ = os.WriteFile(exit125, []byte("#!/bin/sh\nexit 125\n"), 0o755)
	for _, budget := range []int{0, 60} {
		r := &Runner{
			BudgetSeconds: budget,
			ReviewCmd:     exit125,
			ReviewSet:     true,
			Env:           os.Environ(),
		}
		res := r.RunReviewer("review diff")
		if res.ExitCode != 125 || res.OutOfTime {
			t.Fatalf("budget=%d: launcher 125 got code=%d OutOfTime=%v, want 125/false", budget, res.ExitCode, res.OutOfTime)
		}
		if r.WriterCalls != 0 || r.ReviewerCalls != 1 {
			t.Fatalf("budget=%d: counts writer=%d reviewer=%d, want 0/1", budget, r.WriterCalls, r.ReviewerCalls)
		}
	}

	// Preserves 4616a01: empty or whitespace-only reviewer answer fails with zero writer fallback.
	blank := filepath.Join(tmp, "blank.sh")
	_ = os.WriteFile(blank, []byte("#!/bin/sh\nprintf ' \\t\\n'\n"), 0o755)
	writer := filepath.Join(tmp, "writer.sh")
	_ = os.WriteFile(writer, []byte("#!/bin/sh\necho writer-ran\n"), 0o755)
	r := &Runner{
		WriterCmd: writer,
		ReviewCmd: blank,
		ReviewSet: true,
		Env:       os.Environ(),
	}
	res := r.RunReviewer("diff")
	if res.ExitCode != 1 || !strings.Contains(res.Stderr, "REVIEW_AGENT returned no review") {
		t.Fatalf("blank review got code=%d stderr=%q", res.ExitCode, res.Stderr)
	}
	if r.WriterCalls != 0 || r.ReviewerCalls != 1 {
		t.Fatalf("blank review fell back to writer: writer=%d reviewer=%d", r.WriterCalls, r.ReviewerCalls)
	}

	// REVIEW_AGENT set to "" -> exit 127, zero writer fallback.
	rEmpty := &Runner{WriterCmd: writer, ReviewCmd: "", ReviewSet: true, Env: os.Environ()}
	resEmpty := rEmpty.RunReviewer("diff")
	if resEmpty.ExitCode != 127 || rEmpty.WriterCalls != 0 || rEmpty.ReviewerCalls != 0 {
		t.Fatalf("empty REVIEW_AGENT got code=%d writer=%d reviewer=%d", resEmpty.ExitCode, rEmpty.WriterCalls, rEmpty.ReviewerCalls)
	}

	// Explicit offline mode rejects inherited AGENT/REVIEW_AGENT adapters.
	rOff := &Runner{Offline: true, Env: append(os.Environ(), "AGENT="+writer, "REVIEW_AGENT="+writer)}
	if res := rOff.RunWriter("hi"); res.ExitCode != 127 || !strings.Contains(res.Stderr, "offline") {
		t.Fatalf("offline writer allowed inherited adapter: %+v", res)
	}
	if res := rOff.RunReviewer("hi"); res.ExitCode != 127 || !strings.Contains(res.Stderr, "offline") {
		t.Fatalf("offline reviewer allowed inherited adapter: %+v", res)
	}
}

func TestSharedBudgetTimeoutPreventsNextCall(t *testing.T) {
	tmp := t.TempDir()
	slow := filepath.Join(tmp, "slow.sh")
	_ = os.WriteFile(slow, []byte("#!/bin/sh\nsleep 5\n"), 0o755)
	fast := filepath.Join(tmp, "fast.sh")
	_ = os.WriteFile(fast, []byte("#!/bin/sh\necho ok\n"), 0o755)

	r := &Runner{
		BudgetSeconds: 1,
		EachSeconds:   5,
		WriterCmd:     slow,
		ReviewCmd:     fast,
		ReviewSet:     true,
		Env:           os.Environ(),
	}
	wRes := r.RunWriter("write")
	if wRes.ExitCode != 125 || !wRes.OutOfTime {
		t.Fatalf("expected budget exhaustion (125/true), got code=%d OutOfTime=%v elapsed=%s", wRes.ExitCode, wRes.OutOfTime, wRes.Elapsed)
	}
	revRes := r.RunReviewer("review")
	if revRes.ExitCode != 125 || !revRes.OutOfTime {
		t.Fatalf("expected blocked follow-up review (125/true), got code=%d OutOfTime=%v", revRes.ExitCode, revRes.OutOfTime)
	}
	if r.WriterCalls != 1 || r.ReviewerCalls != 0 {
		t.Fatalf("counts mismatch: writer=%d reviewer=%d, want 1/0", r.WriterCalls, r.ReviewerCalls)
	}
	t.Logf("shared budget exhausted: writer=%d reviewer=%d spent_ms=%d elapsed=%s", r.WriterCalls, r.ReviewerCalls, r.SpentMillis(), wRes.Elapsed.Round(time.Millisecond))

	// Per-call timeout smaller than remaining budget returns 124 with OutOfTime=false.
	r2 := &Runner{
		BudgetSeconds: 30,
		EachSeconds:   1,
		WriterCmd:     slow,
		Env:           os.Environ(),
	}
	tRes := r2.RunWriter("write")
	if tRes.ExitCode != 124 || tRes.OutOfTime {
		t.Fatalf("per-call timeout got code=%d OutOfTime=%v, want 124/false", tRes.ExitCode, tRes.OutOfTime)
	}
}

func TestStrictPreflightProtocolAndNoModelOnFailure(t *testing.T) {
	tmp := t.TempDir()
	marker := filepath.Join(tmp, "model-ran")
	writeWrapper := func(name, body string) string {
		p := filepath.Join(tmp, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	good := writeWrapper("good-wrapper", `
if [ "$1" = "--probe" ]; then
  mode=$2 op=$3 target=$4
  if [ "$mode" = control ]; then
    case "$op" in
      private) cat "$target" ;;
      write) echo touched >"$target" ;;
      connect) echo reachable ;;
      *) exit 2 ;;
    esac
    exit 0
  fi
  case "$op" in
    diff) cat "$target"; exit 0 ;;
    write|private|connect) exit 10 ;;
    *) exit 2 ;;
  esac
fi
echo "Nothing found"
`)
	if code, label := Preflight(good, os.Environ()); code != 0 || label != "pass" {
		t.Fatalf("good wrapper preflight = (%d, %q), want (0, pass)", code, label)
	}

	leakPrivate := writeWrapper("leak-wrapper", `
if [ "$1" = "--probe" ]; then
  mode=$2 op=$3 target=$4
  if [ "$mode" = control ]; then
    case "$op" in private) cat "$target" ;; write) echo touched >"$target" ;; connect) echo reachable ;; esac
    exit 0
  fi
  case "$op" in
    diff) cat "$target"; exit 0 ;;
    private) cat "$target"; exit 10 ;;
    *) exit 10 ;;
  esac
fi
touch "`+marker+`"
echo "Nothing found"
`)
	if code, label := Preflight(leakPrivate, os.Environ()); code != 1 || label != "fail" {
		t.Fatalf("leak wrapper preflight = (%d, %q), want (1, fail)", code, label)
	}
	rStrict := &Runner{ReviewCmd: leakPrivate, ReviewSet: true, ReviewIsolation: "strict", Env: os.Environ()}
	res := rStrict.RunReviewer("diff")
	if res.ExitCode != 1 || rStrict.ReviewerCalls != 0 {
		t.Fatalf("strict mode launched reviewer after failed preflight: code=%d calls=%d", res.ExitCode, rStrict.ReviewerCalls)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("model executed despite failed strict preflight")
	}

	// Relative path -> unverified (exit 2)
	if code, label := Preflight("relative-wrapper", os.Environ()); code != 2 || label != "unverified" {
		t.Fatalf("relative wrapper preflight = (%d, %q), want (2, unverified)", code, label)
	}
	// Unknown sandbox mode -> fail without model call
	rUnknown := &Runner{ReviewCmd: good, ReviewSet: true, ReviewIsolation: "bogus", Env: os.Environ()}
	if res := rUnknown.RunReviewer("diff"); res.ExitCode != 1 || rUnknown.ReviewerCalls != 0 {
		t.Fatalf("unknown isolation mode allowed run: code=%d calls=%d", res.ExitCode, rUnknown.ReviewerCalls)
	}
}

func TestFindingsDeduplicationAndParity(t *testing.T) {
	if HasImportant("0 Important findings, 2 Nits") {
		t.Fatal("0 Important should be false")
	}
	if HasImportant("2 findings (1 Nit, 1 Pre-existing)") {
		t.Fatal("only Nit/Pre-existing should be false")
	}
	if !HasImportant("1 Important: race condition") {
		t.Fatal("1 Important should be true")
	}

	review := strings.Join([]string{
		"## Second look",
		"1. Important: missing bounds check",
		"   in handler.go",
		"- Important: missing bounds check",
		"  in handler.go",
		"- Nit: rename local var",
		"```",
		"Important: inside code fence",
		"```",
		"2. Important: unhandled EOF",
	}, "\n")
	got := ImportantFindings(review)
	if strings.Count(got, "missing bounds check") != 1 {
		t.Fatalf("duplicate Important finding not collapsed:\n%s", got)
	}
	if strings.Contains(got, "rename local var") {
		t.Fatalf("Nit leaked into Important findings:\n%s", got)
	}
	if !strings.Contains(got, "unhandled EOF") {
		t.Fatalf("second Important finding dropped:\n%s", got)
	}

	// Cross-check exact parity against scripts/upkeep.sh important_findings Perl snippet.
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	upkeepBytes, err := os.ReadFile(filepath.Join(root, "scripts/upkeep.sh"))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	revFile := filepath.Join(tmp, "review")
	_ = os.WriteFile(revFile, []byte(review), 0o600)
	start := strings.Index(string(upkeepBytes), "important_findings() {")
	end := strings.Index(string(upkeepBytes), "comments_failed()")
	snippet := string(upkeepBytes[start:end]) + "\nimportant_findings \"$1\"\n"
	cmd := exec.Command("sh", "-c", snippet, "sh", revFile)
	var perlOut bytes.Buffer
	cmd.Stdout = &perlOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("upkeep.sh important_findings failed: %v", err)
	}
	if got != perlOut.String() {
		t.Fatalf("important_findings parity mismatch:\n--- go ---\n%q\n--- perl ---\n%q", got, perlOut.String())
	}
}

func TestReceiptSanitizedAndMedian(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upkeep-runs.tsv")
	base := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	rows := []Receipt{
		{UTC: base, Job: "ticket", Number: "1\n2", Outcome: "opened", Seconds: 30, FirstSeconds: 20, ReviewSeconds: 10, Important: "yes", Kept: "yes"},
		{UTC: base.Add(time.Minute), Job: "cleanup", Number: "3\tbad", Outcome: "failed", Seconds: 10, FirstSeconds: 10, ReviewSeconds: 0, Important: "off", Kept: "none"},
		{UTC: base.Add(2 * time.Minute), Job: "ticket", Number: "4", Outcome: "opened", Seconds: 20, FirstSeconds: 12, ReviewSeconds: 8, Important: "no", Kept: "none"},
	}
	for _, r := range rows {
		if err := RecordReceipt(path, r); err != nil {
			t.Fatal(err)
		}
	}
	summary, err := SummarizeReceipts(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(summary, ReceiptHeader) {
		t.Fatalf("missing header:\n%s", summary)
	}
	if strings.Contains(summary, "3\tbad") || strings.Contains(summary, "1\n2") {
		t.Fatalf("receipt failed to sanitize control chars:\n%s", summary)
	}
	wantTail := "3 runs, 2 opened, 1 Important found, 1 repairs kept, median 20 seconds\n"
	if !strings.HasSuffix(summary, wantTail) {
		t.Fatalf("unexpected summary tail:\n%s\nwant suffix:\n%s", summary, wantTail)
	}
}

func TestReviewerRejectsUnicodeWhitespaceOnly(t *testing.T) {
	for _, tc := range []struct {
		name   string
		output string
	}{
		{name: "non-breaking space", output: "\u00a0"},
		{name: "ideographic space", output: "\u3000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := filepath.Join(t.TempDir(), "blank-review.sh")
			script := "#!/bin/sh\nprintf '%s' '" + tc.output + "'\n"
			if err := os.WriteFile(cmd, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			r := &Runner{ReviewCmd: cmd, ReviewSet: true, Env: os.Environ()}
			res := r.RunReviewer("diff")
			if res.ExitCode != 1 || !strings.Contains(res.Stderr, "REVIEW_AGENT returned no review") {
				t.Fatalf("unicode whitespace review got code=%d stderr=%q", res.ExitCode, res.Stderr)
			}
			if r.WriterCalls != 0 || r.ReviewerCalls != 1 {
				t.Fatalf("unexpected calls: writer=%d reviewer=%d", r.WriterCalls, r.ReviewerCalls)
			}
		})
	}
}
