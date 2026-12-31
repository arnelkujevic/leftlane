package acceptance

import (
	"context"
	"strings"
	"testing"
	"time"
)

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
			output: strings.Repeat("prefix ", 800) + "AssertionError: expected 0 errors got 1" + strings.Repeat("suffix ", 500) + "\nfinal diagnostic\n",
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
	if reply.Decision != "block" {
		t.Fatalf("timed-out reply = %+v, want block", reply)
	}
	if got := len(reply.Reason); got > 8200 {
		t.Fatalf("timed-out reply has %d bytes, want at most 8200", got)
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
