package check

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/settings"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSuiteVerdicts(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("LIMIT_DEADLINE", "")
	t.Setenv("LEFTLANE_TIMINGS", "must not leak")
	for name, script := range map[string]string{
		"agents": "echo WRONG >launched",
		"drill":  `[ "$1" = "/fixture/cli" ] && echo 'ok    drill cli argument' || { echo drill-missing; exit 1; }`,
		"land":   `[ "$1" = "/fixture/cli" ] && echo 'ok    land cli argument' || { echo land-missing; exit 1; }`,
		"stop":   "echo nothing",
		"verify": "exit 2",
		"upkeep": "echo ok; exec sleep 10",
		"policy": `[ "$1" = "/fixture/cli" ] && [ -z "$LEFTLANE_TIMINGS" ] && echo ok`,
		"extra":  "echo ok; echo ok",
	} {
		write(t, "tests/"+name+".test.sh", script)
	}
	names, err := suites()
	if err != nil || strings.Join(names, ",") != "drill,extra,land,policy,stop,upkeep,verify" {
		t.Fatalf("manifest %v: %v", names, err)
	}
	timing := t.TempDir()
	log := filepath.Join(timing, "suites.tsv")
	write(t, log, "")
	var out bytes.Buffer
	if run(names, 1, "/fixture/cli", root, timing, &out) == nil {
		t.Fatal("failed suites passed")
	}
	if _, err := os.Stat("launched"); !os.IsNotExist(err) {
		t.Fatal("ran live agents")
	}
	var red []string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasSuffix(line, ".test.sh is red") {
			red = append(red, strings.SplitN(line, ".", 2)[0])
		}
	}
	if strings.Join(red, ",") != "stop,upkeep,verify" || !strings.Contains(out.String(), "ok    drill cli argument\n") || !strings.Contains(out.String(), "ok    land cli argument\n") {
		t.Fatal(out.String())
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(rows) != len(names) {
		t.Fatal(string(data))
	}
	for i, want := range []string{"0,1", "0,2", "0,1", "0,1", "0,0", "124,1", "2,0"} {
		fields := strings.Split(rows[i], "\t")
		if len(fields) != 7 || fields[0] != names[i] || strings.Join(fields[4:6], ",") != want ||…878 tokens truncated…ut, &errBuf); code != 2 {
		t.Fatalf("no args: exit %d, want 2", code)
	}
	if out.Len() != 0 || !strings.Contains(errBuf.String(), "usage:") {
		t.Fatalf("no args: stdout=%q stderr=%q", out.String(), errBuf.String())
	}
}

func TestUnknownSubcommandNoSideEffects(t *testing.T) {
	dir := t.TempDir()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	var out, errBuf bytes.Buffer
	if code := Run([]string{"bogus"}, &out, &errBuf); code != 2 {
		t.Fatalf("bogus: exit %d, want 2", code)
	}
	if out.Len() != 0 {
		t.Fatalf("bogus: unexpected stdout %q", out.String())
	}
	if !strings.Contains(errBuf.String(), "unknown command: bogus") || !strings.Contains(errBuf.String(), "usage:") {
		t.Fatalf("bogus: stderr %q missing error/usage", errBuf.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("bogus created files in cwd: %v", entries)
	}
}

func TestSnapshotBadArgs(t *testing.T) {
	cases := [][]string{
		{"snapshot"},
		{"snapshot", "proj"},
		{"snapshot", "--kit"},
		{"snapshot", "--kit", "k"},
		{"snapshot", "--kit", "k", "p1", "p2"},
		{"snapshot", "--unknown", "p"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		if code := Run(args, &out, &errBuf); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
		if out.Len() != 0 || !strings.Contains(errBuf.String(), "usage:") {
			t.Fatalf("%v: stdout=%q stderr=%q", args, out.String(), errBuf.String())
		}
	}
}

func TestLimitBadArgs(t *testing.T) {
	cases := [][]string{
		{"limit"},
		{"limit", "5"},
		{"limit", "0", "true"},
		{"limit", "abc", "true"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		if code := Run(args, &out, &errBuf); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
		if out.Len() != 0 || !strings.Contains(errBuf.String(), "usage:") {
			t.Fatalf("%v: stdout=%q stderr=%q", args, out.String(), errBuf.String())
		}
	}
}

func TestVerifyBadArgs(t *testing.T) {
	cases := [][]string{
		{"verify"},
		{"verify", "proj"},
		{"verify", "--kit"},
		{"verify", "--kit", "k"},
		{"verify", "--kit", "k", "--tool"},
		{"verify", "--kit", "k", "--unknown", "proj"},
		{"verify", "--kit", "k", "--team", "--tool", "cargo", "proj"},
		{"verify", "--kit", "k", "--team", "proj", "a.patch"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		if code := Run(args, &out, &errBuf); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
		if out.Len() != 0 || !strings.Contains(errBuf.String(), "usage:") {
			t.Fatalf("%v: stdout=%q stderr=%q", args, out.String(), errBuf.String())
		}
	}
}

func TestTicketBadArgs(t *testing.T) {
	cases := [][]string{
		{"ticket"},
		{"ticket", "unknown"},
		{"ticket", "pending-question", "extra"},
		{"ticket", "pack-comments"},
		{"ticket", "pack-comments", "--budget", "-1", "--role", "writer"},
		{"ticket", "fit-body"},
		{"ticket", "match-paths"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		if code := Run(args, &out, &errBuf); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
		if out.Len() != 0 || errBuf.Len() == 0 {
			t.Fatalf("%v: stdout=%q stderr=%q", args, out.String(), errBuf.String())
		}
	}
}

func TestRunnerBadArgs(t *testing.T) {
	cases := [][]string{
		{"runner"},
		{"runner", "unknown"},
		{"runner", "preflight", "a", "b"},
		{"runner", "has-important"},
		{"runner", "important-findings"},
		{"runner", "runs"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		if code := Run(args, &out, &errBuf); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
		if out.Len() != 0 || errBuf.Len() == 0 {
			t.Fatalf("%v: stdout=%q stderr=%q", args, out.String(), errBuf.String())
		}
	}
}

func TestPublicationBadArgs(t *testing.T) {
	cases := [][]string{
		{"publication"},
		{"publication", "unknown"},
		{"publication", "lock"},
		{"publication", "lock", "--path", "p", "--guard", "g", "--pid", "-1", "--action", "acquire"},
		{"publication", "reconcile"},
		{"publication", "reconcile", "--branch", "ticket/1"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		if code := Run(args, &out, &errBuf); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
		if out.Len() != 0 || errBuf.Len() == 0 {
			t.Fatalf("%v: stdout=%q stderr=%q", args, out.String(), errBuf.String())
		}
	}
}

func TestUpkeepBadArgs(t *testing.T) {
	cases := [][]string{
		{"upkeep"},
		{"upkeep", "unknown"},
		{"upkeep", "prioritize-prs"},
		{"upkeep", "prioritize-prs", "--bad"},
		{"upkeep", "split-parse", "--bad"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		if code := Run(args, &out, &errBuf); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
		if out.Len() != 0 || errBuf.Len() == 0 {
			t.Fatalf("%v: stdout=%q stderr=%q", args, out.String(), errBuf.String())
		}
	}
}

func TestLandBadArgs(t *testing.T) {
	cases := [][]string{
		{"land"},
		{"land", "unknown"},
		{"land", "validate"},
		{"land", "validate", "--base"},
		{"land", "validate", "--base", "main", "--bad"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		if code := Run(args, &out, &errBuf); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
		if out.Len() != 0 || errBuf.Len() == 0 {
			t.Fatalf("%v: stdout=%q stderr=%q", args, out.String(), errBuf.String())
		}
	}
}

func TestHookSettingsRoute(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"hook", "stop"}, true},
		{[]string{"hook", "pre-push"}, true},
		{[]string{"hook", "unknown"}, false},
		{[]string{"land", "42"}, true},
		{[]string{"land", "validate"}, false},
		{[]string{"version"}, false},
	} {
		if got := commandNeedsSettings(tc.args); got != tc.want {
			t.Fatalf("commandNeedsSettings(%v) = %t, want %t", tc.args, got, tc.want)
		}
	}
}

func TestReleaseBadArgs(t *testing.T) {
	cases := [][]string{
		{"release"},
		{"release", "--unknown"},
		{"release", "build"},
		{"release", "pin"},
		{"release", "pin", "0.5.0-rc.1"},
		{"release", "--dry-run"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		if code := Run(args, &out, &errBuf); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
		if out.Len() != 0 || errBuf.Len() == 0 {
			t.Fatalf("%v: stdout=%q stderr=%q", args, out.String(), errBuf.String())
		}
	}
}
