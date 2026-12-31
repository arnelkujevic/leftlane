package acceptance

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStopAcceptanceKeepsShortFailureOutputIntact(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf '%s' "$CHECK_OUTPUT"
exit 1
`, false)
	env["CHECK_OUTPUT"] = "FAIL  short_assertion: expected 1 got 2\nfinal short diagnostic\n"
	writeFile(t, entry.root, "change.go", "package change\n", 0o644)

	reply := runStop(t, entry, env, "short")
	if reply.Decision != "block" ||
		!strings.Contains(reply.Reason, "FAIL  short_assertion: expected 1 got 2") ||
		!strings.Contains(reply.Reason, "final short diagnostic") ||
		strings.Contains(reply.Reason, "omitted") {
		t.Fatalf("short failure reply = %+v, want intact blocking output", reply)
	}
}

func TestStopAcceptanceKeepsLongDiagnosticBoundaries(t *testing.T) {
	var eslint strings.Builder
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&eslint, "%d:5  error  Unexpected any, use a type that says more about it\n", i)
	}
	eslint.WriteString("\n✖ 200 problems (200 errors, 0 warnings)\n")

	cases := []struct {
		name   string
		output string
		want   []string
		minLen int
	}{
		{
			name:   "long lint JSON line before short summary",
			output: "{" + strings.Repeat("x", 22000) + " REAL_BUG 1}\nred: lint\n",
			want:   []string{"REAL_BUG 1", "red: lint"},
		},
		{
			name:   "long lint JSON line before failure summary",
			output: "{" + strings.Repeat("x", 22000) + " REAL_BUG 1}\nFAIL lint\n",
			want:   []string{"REAL_BUG 1", "FAIL lint"},
		},
		{
			name: "harmless first match leaves room for late failure",
			output: "fatal: No names found, cannot describe anything.\n" +
				strings.Repeat(strings.Repeat("a", 110)+"\n", 90) +
				"src/a.ts: REAL_BUG 2\n" +
				strings.Repeat(strings.Repeat("b", 110)+"\n", 40),
			want: []string{"No names found", "REAL_BUG 2"},
		},
		{
			name: "Java closing summary keeps the earlier error",
			output: "Cart.java:14: error: cannot find REAL_BUG\n" +
				strings.Repeat(strings.Repeat("w", 110)+"\n", 90) +
				"FAILURE: Build failed with an exception.\n",
			want: []string{"REAL_BUG", "FAILURE: Build failed"},
		},
		{
			name: "late assertion marker in a long line",
			output: strings.Repeat(strings.Repeat("s", 236)+"\n", 2) +
				strings.Repeat("y", 2300) + " AssertionError: REAL_BUG\n" +
				strings.Repeat(strings.Repeat("t", 110)+"\n", 90),
			want: []string{"AssertionError: REAL_BUG", "omitted"},
		},
		{
			name: "passing error summaries do not hide the failure",
			output: "test_x ... ok (ValueError: bad)\nError: 0, Warning: 2\nhandles Exception: ok\n" +
				strings.Repeat(strings.Repeat("p", 110)+"\n", 60) +
				"FAIL  real_bug: expected 1 got 2\n" +
				strings.Repeat(strings.Repeat("t", 110)+"\n", 90) +
				"final_diag\n",
			want: []string{"FAIL  real_bug: expected 1 got 2", "omitted", "final_diag"},
		},
		{
			name:   "eslint marker at end keeps preceding context",
			output: eslint.String(),
			want:   []string{"199:5  error", "200 problems"},
			minLen: 7001,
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

			reply := runStop(t, entry, env, "long")
			if reply.Decision != "block" || len(reply.Reason) > 8200 || len(reply.Reason) < tc.minLen {
				t.Fatalf("bounded failure reply has %d bytes: %+v", len(reply.Reason), reply)
			}
			for _, want := range tc.want {
				if !strings.Contains(reply.Reason, want) {
					t.Errorf("failure reply omitted %q: %+v", want, reply)
				}
			}
		})
	}
}

func TestStopAcceptanceSearchesLongOutputPromptly(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf '%120000s\\n' ''
printf '%72000s\\n' ''
printf 'end\\n'
exit 1
`, false)
	writeFile(t, entry.root, "change.go", "package change\n", 0o644)

	started := time.Now()
	reply := runStop(t, entry, env, "speed")
	if elapsed := time.Since(started); elapsed >= 5*time.Second {
		t.Fatalf("long output search took %s, want under 5 seconds", elapsed)
	}
	if reply.Decision != "block" || len(reply.Reason) > 8200 {
		t.Fatalf("long output reply = %+v, want a bounded blocking reply", reply)
	}
}

func TestStopAcceptanceLeavesNoPersistentFailureLog(t *testing.T) {
	_, entry, env := newStopFixture(t, `#!/bin/sh
printf 'FAIL  short_assertion: expected 1 got 2\n'
exit 1
`, false)
	writeFile(t, entry.root, "change.go", "package change\n", 0o644)

	reply := runStop(t, entry, env, "no-log")
	if reply.Decision != "block" {
		t.Fatalf("failure reply = %+v, want block", reply)
	}

	logDir := filepath.Join(entry.root, ".git", "agent-check")
	var unexpected []string
	err := filepath.WalkDir(logDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || strings.HasPrefix(entry.Name(), "tries-") || entry.Name() == "green" {
			return nil
		}
		unexpected = append(unexpected, path)
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if len(unexpected) != 0 {
		t.Fatalf("failed check left persistent logs: %v", unexpected)
	}
}
