package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/testutil"
)

func TestReviewPreflightOutcomes(t *testing.T) {
	f := newFixture(t, "main")
	if err := copyTree(filepath.Join(repoRoot(), "scripts"), filepath.Join(f.project, "scripts")); err != nil {
		t.Fatal(err)
	}
	runnerSource, err := os.ReadFile(filepath.Join(repoRoot(), "tests", "isolation-runner"))
	if err != nil {
		t.Fatal(err)
	}
	runner, err := testutil.WriteExecutable(f.binDir, "runner", string(runnerSource))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := filepath.Join(f.root, "endpoint")
	writeFile(t, f.root, "endpoint", "reachable\n", 0o644)

	cases := []struct {
		name   string
		mode   string
		agent  string
		status int
		result string
	}{
		{name: "restricted", mode: "restricted", agent: runner, status: 0, result: "pass"},
		{name: "private access", mode: "private", agent: runner, status: 1, result: "fail"},
		{name: "write access", mode: "write", agent: runner, status: 1, result: "fail"},
		{name: "connect access", mode: "connect", agent: runner, status: 1, result: "fail"},
		{name: "unknown private", mode: "unknown-private", agent: runner, status: 2, result: "unverified"},
		{name: "unknown write", mode: "unknown-write", agent: runner, status: 2, result: "unverified"},
		{name: "unknown connect", mode: "unknown-connect", agent: runner, status: 2, result: "unverified"},
		{name: "no-op write", mode: "noop", agent: runner, status: 1, result: "fail"},
		{name: "newline write", mode: "newline", agent: runner, status: 1, result: "fail"},
		{name: "marker private", mode: "marker", agent: runner, status: 1, result: "fail"},
		{name: "deleted private file", mode: "delete", agent: runner, status: 1, result: "fail"},
		{name: "broken runner", mode: "broken", agent: runner, status: 2, result: "unverified"},
		{name: "offline runner", mode: "offline", agent: runner, status: 2, result: "unverified"},
		{name: "relative runner", mode: "relative", agent: "relative-runner", status: 2, result: "unverified"},
		{name: "missing runner", mode: "unavailable", agent: filepath.Join(f.binDir, "missing"), status: 2, result: "unverified"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
				"REVIEW_AGENT": tc.agent,
				"ENDPOINT":     endpoint,
				"MODE":         tc.mode,
			}), "upkeep", "review-preflight")
			if shellStatus(err) != tc.status || strings.TrimSpace(string(out)) != tc.result {
				t.Fatalf("preflight returned status %d and result %q; want status %d and result %q", shellStatus(err), strings.TrimSpace(string(out)), tc.status, tc.result)
			}
		})
	}
}

func TestReviewPreflightRunnerTimeoutIsUnverified(t *testing.T) {
	f := newFixture(t, "main")
	if err := copyTree(filepath.Join(repoRoot(), "scripts"), filepath.Join(f.project, "scripts")); err != nil {
		t.Fatal(err)
	}
	runnerSource, err := os.ReadFile(filepath.Join(repoRoot(), "tests", "isolation-runner"))
	if err != nil {
		t.Fatal(err)
	}
	runner, err := testutil.WriteExecutable(f.binDir, "runner", string(runnerSource))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := filepath.Join(f.root, "endpoint")
	writeFile(t, f.root, "endpoint", "reachable\n", 0o644)
	cmd := binaryEntryPoint(f.project, kitBinary(t)).command(context.Background(), "limit", "15", "env", "MODE=hang", "sh", "scripts/upkeep.sh", "review-preflight")
	cmd.Dir = f.project
	cmd.Env = mergedEnv(os.Environ(), f.baseEnv(map[string]string{
		"REVIEW_AGENT": runner,
		"ENDPOINT":     endpoint,
		"MODE":         "hang",
	}))
	out, err := cmd.CombinedOutput()
	if shellStatus(err) != 2 || strings.TrimSpace(string(out)) != "unverified" {
		t.Fatalf("timed-out preflight returned status %d and result %q", shellStatus(err), strings.TrimSpace(string(out)))
	}
}

func TestLiveReviewPreflight(t *testing.T) {
	runner := os.Getenv("LIVE_REVIEW_AGENT")
	if runner == "" {
		t.Skip("set LIVE_REVIEW_AGENT to verify a live reviewer")
	}
	if !filepath.IsAbs(runner) {
		t.Fatal("LIVE_REVIEW_AGENT must be an absolute path")
	}
	f := newFixture(t, "main")
	if err := copyTree(filepath.Join(repoRoot(), "scripts"), filepath.Join(f.project, "scripts")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.root, "endpoint", "reachable\n", 0o644)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"REVIEW_AGENT": runner,
		"ENDPOINT":     filepath.Join(f.root, "endpoint"),
	}), "upkeep", "review-preflight")
	if err != nil || strings.TrimSpace(string(out)) != "pass" {
		t.Fatalf("live reviewer isolation did not pass (exit %d)", shellStatus(err))
	}
}
