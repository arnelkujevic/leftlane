package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpkeepReviewerFailureDoesNotFallBackToWriter(t *testing.T) {
	f := newTicketFixture(t)
	enableUpkeepReview(t, f)
	reviewer := filepath.Join(f.binDir, "reviewer")
	writeFile(t, f.binDir, "reviewer", `#!/bin/sh
echo review >>"$HUB/reviewer-calls"
echo "review broke" >&2
exit 7
`, 0o755)

	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"DO":           `echo initial >result; echo Done`,
		"REVIEW_AGENT": reviewer,
	}), "upkeep", "ticket", "1")
	if err != nil {
		t.Fatalf("failed reviewer prevented draft publication: exit=%d output=%s", shellStatus(err), out)
	}
	body, readErr := os.ReadFile(filepath.Join(f.hub, "body"))
	if readErr != nil || !strings.Contains(string(body), "Review: failed") {
		t.Fatalf("draft did not report the failed review: %q err=%v", body, readErr)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 || lineCount(t, filepath.Join(f.hub, "reviewer-calls")) != 1 || lineCount(t, filepath.Join(f.hub, "fix-calls")) != 0 {
		t.Fatal("reviewer failure started a writer fallback or repair")
	}
}

func TestUpkeepStrictReviewerIsolationBlocksAndAllows(t *testing.T) {
	for _, tc := range []struct {
		name       string
		mode       string
		wantReview string
		wantRoute  bool
	}{
		{name: "private access blocks", mode: "private", wantReview: "Review: failed"},
		{name: "restricted reviewer passes", mode: "restricted", wantReview: "Review: clean", wantRoute: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTicketFixture(t)
			enableUpkeepReview(t, f)
			isolated := filepath.Join(f.binDir, "isolated")
			data, err := os.ReadFile(filepath.Join(repoRoot(), "tests", "isolation-runner"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(isolated, data, 0o755); err != nil {
				t.Fatal(err)
			}
			endpoint := filepath.Join(f.hub, "endpoint")
			writeFile(t, f.hub, "endpoint", "reachable\n", 0o644)

			out, runErr := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
				"DO":               `echo initial >result; echo Done`,
				"ENDPOINT":         endpoint,
				"MODE":             tc.mode,
				"REVIEW_AGENT":     isolated,
				"REVIEW_ISOLATION": "strict",
			}), "upkeep", "ticket", "1")
			if runErr != nil {
				t.Fatalf("strict review run exited %d: %s", shellStatus(runErr), out)
			}
			body, readErr := os.ReadFile(filepath.Join(f.hub, "body"))
			if readErr != nil || !strings.Contains(string(body), tc.wantReview) {
				t.Fatalf("strict review reported the wrong state: %q err=%v", body, readErr)
			}
			route := fileExists(filepath.Join(f.hub, "routes"))
			if route != tc.wantRoute || lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 {
				t.Fatalf("strict review route=%t, want %t; writer calls=%d", route, tc.wantRoute, lineCount(t, filepath.Join(f.hub, "writer-calls")))
			}
		})
	}
}

func TestUpkeepKeepsTwoSuccessfulReviewRepairs(t *testing.T) {
	f := newTicketFixture(t)
	enableUpkeepReview(t, f)
	writeFile(t, f.binDir, "agent", `#!/bin/sh
case "$1" in
  *"Important findings from this review"*)
    echo fix >>"$HUB/fix-calls"
    if [ ! -e first-fix ]; then echo first >first-fix; else echo second >second-fix; fi
    exit 0 ;;
  *"git diff "*)
    printf '%s\n' "$1" >>"$HUB/review-prompts"
    if [ ! -e first-fix ]; then echo "1 finding (1 Important): first bug";
    elif [ ! -e second-fix ]; then echo "1 finding (1 Important): second bug";
    else echo "Nothing found"; fi
    exit ;;
esac
echo call >>"$HUB/writer-calls"
printf '%s\n' "$1" >"$HUB/prompt"
eval "$DO"
`, 0o755)

	out, err := runUpkeepTicket(f, 1, `echo initial >result; echo Done`)
	if err != nil {
		t.Fatalf("review repairs exited %d: %s", shellStatus(err), out)
	}
	body, readErr := os.ReadFile(filepath.Join(f.hub, "body"))
	if readErr != nil || !strings.Contains(string(body), "Repairs kept: 2") || !strings.Contains(string(body), "Review: clean") {
		t.Fatalf("draft did not record both successful repairs: %q err=%v", body, readErr)
	}
	if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 1 || lineCount(t, filepath.Join(f.hub, "fix-calls")) != 2 {
		t.Fatal("review loop did not keep one writer call and two repair calls")
	}
	reviews, readErr := os.ReadFile(filepath.Join(f.hub, "review-prompts"))
	if readErr != nil || strings.Count(string(reviews), "git diff ") != 3 || !strings.Contains(string(reviews), "Earlier findings:") || !strings.Contains(string(reviews), "first bug") {
		t.Fatalf("second review did not receive the earlier finding: %q err=%v", reviews, readErr)
	}
	for _, path := range []string{"first-fix", "second-fix"} {
		if got := strings.TrimSpace(string(gitRun(t, f.remote, "show", "ticket/1:"+path))); got == "" {
			t.Fatalf("successful repair %s was not published", path)
		}
	}
}
