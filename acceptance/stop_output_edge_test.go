package acceptance

import (
	"errors"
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
	cases := []struct {
		name   string
		output string
		want   []string
		minLen int
	}{
		{
			name:   "long lint line before short summary",
			output: "REAL_BUG 1 " + strings.Repeat("x", 9000) + "\nred: lint\n",
			want:   []string{"REAL_BUG 1", "red: lint"},
		},
		{
			name:   "failure summary after long lint line",
			output: "REAL_BUG 1 " + strings.Repeat("x", 9000) + "\nFAIL lint\n",
			want:   []string{"REAL_BUG 1", "FAIL lint"},
		},
		{
			name:   "late real failure after harmless summary",
			output: "No names found\n" + strings.Repeat("teardown output\n", 500) + "REAL_BUG 2\n",
			want:   []string{"No names found", "REAL_BUG 2", "omitted"},
		},
		{
			name:   "buried failure keeps check command",
			output: strings.Repeat("setup noise\n", 400) + "FAIL  first_assertion: expected 1 got 2\n" + strings.Repeat("teardown output\n", 600) + "final diagnostic: 1 failed\n",
			want:   []string{"scripts/check.sh", "FAIL  first_assertion: expected 1 got 2", "omitted", "final diagnostic: 1 failed"},
		},
		{
			name:   "eslint marker at end keeps preceding context",
			output: strings.Repeat("eslint output: ", 600) + "199:5  error\n200 problems\n",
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
printf '%s' "$CHECK_OUTPUT"
exit 1
`, false)
	env["CHECK_OUTPUT"] = strings.Repeat("ordinary output\n", 65000)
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
