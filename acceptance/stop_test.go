package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

type stopReply struct {
	Decision     string `json:"decision"`
	Reason       string `json:"reason"`
	SystemMessage string `json:"systemMessage"`
}

func TestStopAcceptanceCachesGreenChecksAndInvalidatesOnEdit(t *testing.T) {
	f, entry, env := newStopFixture(t, `#!/bin/sh
printf 'run\n' >>"$CHECK_LOG"
exit 0
`, false)
	runStop(t, entry, env, "one")
	runStop(t, entry, env, "one")
	if got := stopCheckCount(t, env["CHECK_LOG"]); got != 1 {
		t.Fatalf("cached clean checks = %d runs, want 1", got)
	}

	writeFile(t, f.project, "change.go", "package change\n", 0o644)
	runStop(t, entry, env, "one")
	if got := stopCheckCount(t, env["CHECK_LOG"]); got != 2 {
		t.Fatalf("edited project checks = %d runs, want 2", got)
	}
}

func TestStopAcceptanceKeepsRetryCountsPerSession(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf 'run\n' >>"$CHECK_LOG"
if [ -e "$FAIL_FILE" ]; then
  printf 'FAIL  planted_check: expected success\nfinal diagnostic\n'
  exit 1
fi
exit 0
`, false)
	if err := os.WriteFile(env["FAIL_FILE"], []byte("fail"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFile(t, entry.root, "change.go", "package change\n", 0o644)

	first := runStop(t, entry, env, "one")
	if first.Decision != "block" || strings.Contains(first.Reason, "assumption both shared") {
		t.Fatalf("first failed try = %+v, want block without shared-assumption prompt", first)
	}
	second := runStop(t, entry, env, "one")
	if second.Decision != "block" || strings.Contains(second.Reason, "assumption both shared") {
		t.Fatalf("second failed try = %+v, want block without shared-assumption prompt", second)
	}
	third := runStop(t, entry, env, "one")
	if third.Decision != "block" || !strings.Contains(third.Reason, "assumption both shared") {
		t.Fatalf("third failed try = %+v, want shared-assumption prompt", third)
	}
	other := runStop(t, entry, env, "two")
	if other.Decision != "block" || strings.Contains(other.Reason, "assumption both shared") {
		t.Fatalf("other session first try = %+v, want independent retry count", other)
	}
	exhausted := runStop(t, entry, env, "one")
	if exhausted.Decision != "" || exhausted.SystemMessage == "" || !strings.Contains(exhausted.SystemMessage, "still red after three tries") {
		t.Fatalf("exhausted session = %+v, want an allow response saying the check is still red", exhausted)
	}
}

func TestStopAcceptanceBoundsFailureOutputAndKeepsDiagnostics(t *testing.T) {
	check := `#!/bin/sh
i=0
while [ "$i" -lt 1200 ]; do echo before-noise; i=$((i + 1)); done
printf 'FAIL  first_assertion: expected 1 got 2\n'
i=0
while [ "$i" -lt 1200 ]; do echo after-noise; i=$((i + 1)); done
printf 'final diagnostic\n'
exit 1
`
	_, entry, env := newStopFixture(t, check, false)
	writeFile(t, entry.root, "change.go", "package change\n", 0o644)
	reply := runStop(t, entry, env, "one")
	if reply.Decision != "block" || !strings.Contains(reply.Reason, "FAIL  first_assertion") ||
		!strings.Contains(reply.Reason, "omitted") || !strings.Contains(reply.Reason, "final diagnostic") {
		t.Fatalf("bounded failure reply = %+v, want failure, omission marker, and final diagnostic", reply)
	}
	if len(reply.Reason) > 8200 {
		t.Fatalf("failure reason has %d bytes, want at most 8200", len(reply.Reason))
	}
}

func TestStopAcceptanceStopsTimedOutCheck(t *testing.T) {
	check := `#!/bin/sh
printf 'FAIL  before_hang: assertion failed\nwaiting before hang\n'
sleep 30
`
	_, entry, env := newStopFixture(t, check, false)
	writeFile(t, entry.root, "change.go", "package change\n", 0o644)
	env["CHECK_LIMIT"] = "1"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	started := time.Now()
	reply := runStopContext(t, ctx, entry, env, "one")
	if reply.Decision != "block" || !strings.Contains(reply.Reason, "did not finish in 1 seconds") ||
		!strings.Contains(reply.Reason, "before_hang") || !strings.Contains(reply.Reason, "waiting before hang") {
		t.Fatalf("timed-out check reply = %+v, want timeout reason and captured output", reply)
	}
	if elapsed := time.Since(started); elapsed >= 8*time.Second {
		t.Fatalf("timed-out check took %s, want under 8 seconds", elapsed)
	}
}

func TestStopAcceptanceTryFailureIsReported(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf 'check passed\n'
exit 0
`, true)
	writeFile(t, entry.root, "scripts/try.sh", `#!/bin/sh
printf 'try failed\n'
exit 1
`, 0o755)
	reply := runStop(t, entry, env, "one")
	if reply.Decision != "block" || !strings.Contains(reply.Reason, "scripts/try.sh") ||
		!strings.Contains(reply.Reason, "try failed") {
		t.Fatalf("red try reply = %+v, want block with try output", reply)
	}
}

func newStopFixture(t *testing.T, check string, withTry bool) (*fixture, entryPoint, map[string]string) {
	t.Helper()
	f := newFixture(t, "main")
	for _, name := range []string{"stop.sh", "limit"} {
		data, err := os.ReadFile(filepath.Join(repoRoot(), "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, f.project, "scripts/"+name, string(data), 0o755)
	}
	writeFile(t, f.project, "scripts/check.sh", check, 0o755)
	if withTry {
		writeFile(t, f.project, "scripts/try.sh", "#!/bin/sh\nexit 0\n", 0o755)
	}
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "base")
	env := f.baseEnv(map[string]string{
		"CHECK_LOG": filepath.Join(f.hub, "checks"),
		"FAIL_FILE": filepath.Join(f.hub, "fail"),
	})
	return f, shellEntryPoint(f.project), env
}

func runStop(t *testing.T, entry entryPoint, env map[string]string, session string) stopReply {
	t.Helper()
	return runStopContext(t, context.Background(), entry, env, session)
}

func runStopContext(t *testing.T, ctx context.Context, entry entryPoint, env map[string]string, session string) stopReply {
	t.Helper()
	cmd := entry.command(ctx, "stop")
	cmd.Dir = entry.root
	cmd.Env = mergedEnv(os.Environ(), env)
	input, err := json.Marshal(map[string]any{"session_id": session, "stop_hook_active": false})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdin = bytes.NewReader(input)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("stop hook: %v\n%s", err, output)
	}
	if len(output) == 0 {
		return stopReply{}
	}
	var reply stopReply
	if err := json.Unmarshal(output, &reply); err != nil {
		t.Fatalf("stop hook returned invalid JSON: %v\n%s", err, output)
	}
	return reply
}

func stopCheckCount(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "run\n")
}


func TestStopAcceptanceKeepsInvalidUTF8OutputValidJSON(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf 'broken \377 byte\n'
exit 1
`, false)
	writeFile(t, entry.root, "change.go", "package change\n", 0o644)

	reply := runStop(t, entry, env, "one")
	if reply.Decision != "block" || !strings.Contains(reply.Reason, "broken") {
		t.Fatalf("invalid UTF-8 failure reply = %+v, want valid JSON with the failure retained", reply)
	}
}

func TestStopAcceptanceInvalidatesCachedCheckOnModeAndLinkTargetChange(t *testing.T) {
	f, entry, env := newStopFixture(t, `#!/bin/sh
printf 'run\n' >>"$CHECK_LOG"
exit 0
`, false)
	gitRun(t, f.project, "update-ref", "refs/remotes/origin/main", "HEAD")

	writeFile(t, f.project, "tool", "same\n", 0o755)
	runStop(t, entry, env, "one")
	if err := os.Chmod(filepath.Join(f.project, "tool"), 0o644); err != nil {
		t.Fatal(err)
	}
	runStop(t, entry, env, "one")
	if got := stopCheckCount(t, env["CHECK_LOG"]); got != 2 {
		t.Fatalf("executable mode change checks = %d runs, want 2", got)
	}

	writeFile(t, f.project, "one", "same\n", 0o644)
	writeFile(t, f.project, "two", "same\n", 0o644)
	link := filepath.Join(f.project, "link")
	if err := os.Symlink("one", link); err != nil {
		t.Fatal(err)
	}
	runStop(t, entry, env, "one")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("two", link); err != nil {
		t.Fatal(err)
	}
	runStop(t, entry, env, "one")
	if got := stopCheckCount(t, env["CHECK_LOG"]); got != 4 {
		t.Fatalf("link target change checks = %d runs, want 4 total", got)
	}
}

func TestStopAcceptanceStopsTimedOutTry(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf 'check passed\n'
exit 0
`, true)
	writeFile(t, entry.root, "scripts/try.sh", `#!/bin/sh
printf 'waiting before try timeout\n'
sleep 30
`, 0o755)
	env["CHECK_LIMIT"] = "1"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	reply := runStopContext(t, ctx, entry, env, "one")
	if reply.Decision != "block" ||
		!strings.Contains(reply.Reason, "scripts/try.sh did not finish in 1 seconds") ||
		!strings.Contains(reply.Reason, "waiting before try timeout") {
		t.Fatalf("timed-out try reply = %+v, want timeout reason and captured output", reply)
	}
}


func TestStopAcceptanceDoesNotCacheGreenWhenFilesChangeDuringCheck(t *testing.T) {
	f, entry, env := newStopFixture(t, `#!/bin/sh
printf 'run\n' >>"$CHECK_LOG"
if [ ! -e "$RELEASE_FILE" ]; then
  : >"$START_FILE"
  while [ ! -e "$RELEASE_FILE" ]; do sleep 0.01; done
fi
[ ! -e red ]
`, false)
	env["START_FILE"] = filepath.Join(f.hub, "started")
	env["RELEASE_FILE"] = filepath.Join(f.hub, "release")
	writeFile(t, f.project, "red", "red\n", 0o644)

	done := make(chan stopReply, 1)
	go func() {
		done <- runStop(t, entry, env, "race")
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(env["START_FILE"]); err == nil {
			break
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("check did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := os.Remove(filepath.Join(f.project, "red")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(env["RELEASE_FILE"], []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("first stop did not finish")
	}

	writeFile(t, f.project, "red", "red\n", 0o644)
	reply := runStop(t, entry, env, "race")
	if reply.Decision != "block" {
		t.Fatalf("changed file after green check = %+v, want a fresh blocking check", reply)
	}
	if got := stopCheckCount(t, env["CHECK_LOG"]); got != 2 {
		t.Fatalf("mid-check change checks = %d runs, want 2", got)
	}
}


func TestStopAcceptanceSkipsUnchangedMainAndNamesChangedRules(t *testing.T) {
	f, entry, env := newStopFixture(t, `#!/bin/sh
printf 'run\n' >>"$CHECK_LOG"
exit 0
`, false)
	gitRun(t, f.project, "update-ref", "refs/remotes/origin/main", "HEAD")

	reply := runStop(t, entry, env, "one")
	if reply.Decision != "" {
		t.Fatalf("unchanged main = %+v, want no stop reply", reply)
	}
	if got := stopCheckCount(t, env["CHECK_LOG"]); got != 0 {
		t.Fatalf("unchanged main checks = %d runs, want 0", got)
	}

	writeFile(t, f.project, ".agents/a.md", "rule\n", 0o644)
	gitRun(t, f.project, "add", ".agents/a.md")
	gitRun(t, f.project, "commit", "-qm", "add rule")
	gitRun(t, f.project, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitRun(t, f.project, "mv", ".agents/a.md", "b.md")
	writeFile(t, f.project, ".agents/ü.md", "rule\n", 0o644)

	reply = runStop(t, entry, env, "one")
	if !strings.Contains(reply.SystemMessage, ".agents/a.md") ||
		!strings.Contains(reply.SystemMessage, ".agents/ü.md") {
		t.Fatalf("changed rules = %+v, want a system message naming renamed and Unicode rule files", reply)
	}
	if got := stopCheckCount(t, env["CHECK_LOG"]); got != 1 {
		t.Fatalf("changed rule checks = %d runs, want 1", got)
	}
}


func TestStopAcceptanceLimitExitCodesAndDeadline(t *testing.T) {
	f := newFixture(t, "main")
	data, err := os.ReadFile(filepath.Join(repoRoot(), "scripts", "limit"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.project, "scripts/limit", string(data), 0o755)
	entry := shellEntryPoint(f.project)
	env := f.baseEnv(nil)
	run := func(args ...string) ([]byte, int) {
		cmd := entry.command(context.Background(), "limit", args...)
		cmd.Dir = entry.root
		cmd.Env = mergedEnv(os.Environ(), env)
		output, err := cmd.CombinedOutput()
		return output, shellStatus(err)
	}

	if _, code := run("5", "sh", "-c", "exit 7"); code != 7 {
		t.Fatalf("limit exit status = %d, want 7", code)
	}
	if _, code := run("5", "leftlane-missing-command"); code != 127 {
		t.Fatalf("limit missing command status = %d, want 127", code)
	}
	if _, code := run("nonsense", "true"); code == 0 {
		t.Fatal("limit accepted a nonnumeric timeout")
	}
	before := time.Now().Unix()
	output, code := run("30", "sh", "-c", "echo \"$LIMIT_DEADLINE\"")
	if code != 0 {
		t.Fatalf("limit deadline command status = %d, output %s", code, output)
	}
	deadline, err := strconv.ParseInt(strings.TrimSpace(string(output)), 10, 64)
	if err != nil || deadline < before {
		t.Fatalf("limit deadline = %q, want epoch seconds at or after %d", output, before)
	}
	started := time.Now()
	if _, code := run("1", "sh", "-c", "sleep 30"); code != 124 {
		t.Fatalf("limit timeout status = %d, want 124", code)
	}
	if elapsed := time.Since(started); elapsed >= 5*time.Second {
		t.Fatalf("limit timeout took %s, want under 5 seconds", elapsed)
	}
}


func TestStopAcceptanceGreenTryShowsOutput(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf 'check passed\n'
exit 0
`, true)
	writeFile(t, entry.root, "scripts/try.sh", `#!/bin/sh
printf 'try passed\n'
exit 0
`, 0o755)

	reply := runStop(t, entry, env, "one")
	if !strings.Contains(reply.SystemMessage, "try passed") {
		t.Fatalf("green try reply = %+v, want the try output", reply)
	}
}

func TestStopAcceptancePreservesFailureMarkersAcrossLongOutputs(t *testing.T) {
	cases := []struct {
		name   string
		output string
		want   []string
	}{
		{
			name:   "node test cross marker",
			output: strings.Repeat("before noise\n", 1200) + "✖ node_test_failure\n" + strings.Repeat("after noise\n", 1200) + "node final diagnostic\n",
			want:   []string{"✖ node_test_failure", "omitted", "node final diagnostic"},
		},
		{
			name:   "single long line",
			output: "FAIL: single_line_assertion " + strings.Repeat("x", 12000) + " single_line_end",
			want:   []string{"FAIL: single_line_assertion", "omitted", "single_line_end"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, entry, env := newStopFixture(t, `#!/bin/sh
printf '%s' "$CHECK_OUTPUT"
exit 1
`, false)
			env["CHECK_OUTPUT"] = tc.output
			writeFile(t, entry.root, "change.go", "package change\n", 0o644)

			reply := runStop(t, entry, env, "one")
			if reply.Decision != "block" || len(reply.Reason) > 8200 {
				t.Fatalf("long failure reply = %+v, want a bounded blocking reply", reply)
			}
			for _, text := range tc.want {
				if !strings.Contains(reply.Reason, text) {
					t.Errorf("long failure reply omitted %q: %+v", text, reply)
				}
			}
		})
	}
}

func TestStopAcceptanceLimitStopsDescendantProcesses(t *testing.T) {
	f := newFixture(t, "main")
	data, err := os.ReadFile(filepath.Join(repoRoot(), "scripts", "limit"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.project, "scripts/limit", string(data), 0o755)
	entry := shellEntryPoint(f.project)
	pidsFile := filepath.Join(f.hub, "pids")
	env := f.baseEnv(map[string]string{"PIDS_FILE": pidsFile})
	command := "trap '' TERM\nsleep 1000 & echo $! >\"$PIDS_FILE\"\nwait\nsleep 1000 & echo $! >>\"$PIDS_FILE\"\nwait"
	cmd := entry.command(context.Background(), "limit", "1", "sh", "-c", command)
	cmd.Dir = entry.root
	cmd.Env = mergedEnv(os.Environ(), env)
	started := time.Now()
	output, err := cmd.CombinedOutput()
	if shellStatus(err) != 124 {
		t.Fatalf("limit process-tree timeout = %d, output %s", shellStatus(err), output)
	}
	if elapsed := time.Since(started); elapsed >= 5*time.Second {
		t.Fatalf("limit process-tree timeout took %s, want under 5 seconds", elapsed)
	}

	pids, err := os.ReadFile(pidsFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, pid := range strings.Fields(string(pids)) {
		status, err := proc.Command("ps", "-o", "stat=", "-p", pid).CombinedOutput()
		if err != nil && (err.Error() != "exit status 1" || len(bytes.TrimSpace(status)) != 0) {
			t.Fatalf("inspect process %s: %v: %s", pid, err, status)
		}
		state := strings.TrimSpace(string(status))
		if state != "" && !strings.HasPrefix(state, "Z") {
			t.Errorf("limit left process %s in state %q", pid, state)
		}
	}
}


func TestStopAcceptancePreservesEscapedOutputAndFinalLine(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf '%s' "$CHECK_OUTPUT"
exit 1
`, false)
	env["CHECK_OUTPUT"] = "quote \" backslash \\ tab\t umlaut ü colour \x1b[31m\nlast line\n"
	writeFile(t, entry.root, "change.go", "package change\n", 0o644)

	reply := runStop(t, entry, env, "one")
	for _, want := range []string{`quote " backslash \\ tab	 umlaut ü`, "last line"} {
		if !strings.Contains(reply.Reason, want) {
			t.Errorf("failure reply %q does not preserve %q", reply.Reason, want)
		}
	}
	if reply.Decision != "block" {
		t.Fatalf("failure reply = %+v, want block", reply)
	}
}

func TestStopAcceptanceTruncatesOutputWithoutFailureMarker(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf '%s' "$CHECK_OUTPUT"
exit 1
`, false)
	env["CHECK_OUTPUT"] = strings.Repeat("ordinary output\n", 1200) + "very last line\n"
	writeFile(t, entry.root, "change.go", "package change\n", 0o644)

	reply := runStop(t, entry, env, "one")
	if reply.Decision != "block" || len(reply.Reason) > 8200 ||
		!strings.Contains(reply.Reason, "omitted") || !strings.Contains(reply.Reason, "very last line") {
		t.Fatalf("unmarked long output reply = %+v, want a bounded blocking reply with the end", reply)
	}
}

func TestStopAcceptanceFindsFailuresAcrossCommonOutputFormats(t *testing.T) {
	cases := []struct {
		name   string
		output string
		want   []string
	}{
		{
			name:   "exception setup before real failure",
			output: strings.Repeat("Exception during setup\n", 400) + "FAIL  real_bug: expected 1 got 2\n" + strings.Repeat("teardown output\n", 600) + "final diagnostic: 1 failed\n",
			want:   []string{"FAIL  real_bug: expected 1 got 2", "omitted", "final diagnostic: 1 failed"},
		},
		{
			name:   "assertion error mentioning zero errors",
			output: "AssertionError: expected 0 errors got 1\n" + strings.Repeat("teardown output\n", 700) + "assert final diagnostic\n",
			want:   []string{"AssertionError: expected 0 errors got 1", "omitted", "assert final diagnostic"},
		},
		{
			name:   "Go failure mentioning no errors",
			output: "--- FAIL: test handles no errors (0.01s)\n" + strings.Repeat("teardown output\n", 700) + "go final diagnostic\n",
			want:   []string{"--- FAIL: test handles no errors", "omitted", "go final diagnostic"},
		},
		{
			name:   "closing Java build summary",
			output: "REAL_BUG before build summary\n" + strings.Repeat("compile output\n", 700) + "FAILURE: Build failed\n",
			want:   []string{"FAILURE: Build failed", "omitted"},
		},
		{
			name:   "failure marker late in a line",
			output: strings.Repeat("prefix ", 500) + "AssertionError: expected 0 errors got 1" + strings.Repeat("suffix ", 500) + "\nfinal diagnostic\n",
			want:   []string{"AssertionError: expected 0 errors got 1", "omitted", "final diagnostic"},
		},
		{
			name:   "error summaries before a real failure",
			output: "Error: 0 problems\n" + strings.Repeat("passing test output\n", 500) + "FAIL  real_bug: expected 1 got 2\n" + strings.Repeat("teardown output\n", 500) + "final diagnostic\n",
			want:   []string{"FAIL  real_bug: expected 1 got 2", "omitted", "final diagnostic"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, entry, env := newStopFixture(t, `#!/bin/sh
printf '%s' "$CHECK_OUTPUT"
exit 1
`, false)
			env["CHECK_OUTPUT"] = tc.output
			writeFile(t, entry.root, "change.go", "package change\n", 0o644)

			reply := runStop(t, entry, env, "one")
			if reply.Decision != "block" || len(reply.Reason) > 8200 {
				t.Fatalf("failure reply = %+v, want bounded block", reply)
			}
			for _, want := range tc.want {
				if !strings.Contains(reply.Reason, want) {
					t.Errorf("failure reply omitted %q: %q", want, reply.Reason)
				}
			}
		})
	}
}

func TestStopAcceptanceKeepsTimedOutCheckFailureAndFinalOutput(t *testing.T) {
	check := `#!/bin/sh
printf '%s' "$CHECK_OUTPUT"
sleep 30
`
	_, entry, env := newStopFixture(t, check, false)
	env["CHECK_OUTPUT"] = "FAIL  before_hang: assertion failed\n" + strings.Repeat("waiting...\n", 1200) + "waiting before hang\n"
	env["CHECK_LIMIT"] = "1"
	writeFile(t, entry.root, "change.go", "package change\n", 0o644)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reply := runStopContext(t, ctx, entry, env, "one")
	for _, want := range []string{"did not finish in 1 seconds", "before_hang", "omitted", "waiting before hang"} {
		if !strings.Contains(reply.Reason, want) {
			t.Errorf("timed-out reply omitted %q: %q", want, reply.Reason)
		}
	}
	if reply.Decision != "block" || len(reply.Reason) > 8200 {
		t.Fatalf("timed-out reply = %+v, want bounded block", reply)
	}
}

func TestStopAcceptanceNamesPolicyAndOwnerChangesAlongsideTryOutput(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf 'check passed\n'
exit 0
`, true)
	writeFile(t, entry.root, "scripts/try.sh", `#!/bin/sh
printf 'try passed\n'
exit 0
`, 0o755)
	for path, contents := range map[string]string{
		"AGENTS.md":                 "agent rule\n",
		"CLAUDE.md":                 "client rule\n",
		"REVIEW.md":                 "review rule\n",
		"docs/CODEOWNERS":           "owner rule\n",
		"scripts/policy.json":       "{}\n",
		"scripts/render-policy.sh":  "#!/bin/sh\nexit 0\n",
	} {
		writeFile(t, entry.root, path, contents, 0o644)
	}

	reply := runStop(t, entry, env, "one")
	for _, want := range []string{
		"try passed", "AGENTS.md", "CLAUDE.md", "REVIEW.md", "docs/CODEOWNERS",
		"scripts/policy.json", "scripts/render-policy.sh",
	} {
		if !strings.Contains(reply.SystemMessage, want) {
			t.Errorf("green reply omitted %q: %+v", want, reply)
		}
	}
}
