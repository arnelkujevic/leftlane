package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionMatchesRepoFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "VERSION"))
	if err != nil {
		t.Fatalf("read VERSION: %v", err)
	}
	want := strings.TrimSpace(string(b))
	if Version != want {
		t.Fatalf("Version = %q, want %q from VERSION", Version, want)
	}
}

func TestVersionCommand(t *testing.T) {
	for _, arg := range []string{"version", "-v", "--version"} {
		var out, errBuf bytes.Buffer
		if code := Run([]string{arg}, &out, &errBuf); code != 0 {
			t.Fatalf("%s: exit %d, want 0 (stderr=%q)", arg, code, errBuf.String())
		}
		if got, want := out.String(), Version+"\n"; got != want {
			t.Fatalf("%s: stdout %q, want %q", arg, got, want)
		}
		if errBuf.Len() != 0 {
			t.Fatalf("%s: unexpected stderr %q", arg, errBuf.String())
		}
	}
	var out, errBuf bytes.Buffer
	if code := Run([]string{"version", "extra"}, &out, &errBuf); code != 2 {
		t.Fatalf("version extra: exit %d, want 2", code)
	}
	if out.Len() != 0 || !strings.Contains(errBuf.String(), "usage:") {
		t.Fatalf("version extra: stdout=%q stderr=%q", out.String(), errBuf.String())
	}
}

func TestHelpCommand(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		var out, errBuf bytes.Buffer
		if code := Run([]string{arg}, &out, &errBuf); code != 0 {
			t.Fatalf("%s: exit %d, want 0", arg, code)
		}
		if !strings.Contains(out.String(), "usage:") || errBuf.Len() != 0 {
			t.Fatalf("%s: stdout=%q stderr=%q", arg, out.String(), errBuf.String())
		}
	}
}

func TestNoArgsUsage(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := Run(nil, &out, &errBuf); code != 2 {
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
		{"runner", "review-verdict"},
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

func TestRunnerReviewVerdictRejectsProseAndAcceptsJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.json")
	if err := os.WriteFile(path, []byte("Looks good, no findings."), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := Run([]string{"runner", "review-verdict", path}, &out, &errBuf); code != 1 {
		t.Fatalf("prose review: exit %d, want 1", code)
	}
	if out.Len() != 0 || !strings.Contains(errBuf.String(), "review failed") {
		t.Fatalf("prose review: stdout=%q stderr=%q", out.String(), errBuf.String())
	}

	if err := os.WriteFile(path, []byte(`{"findings":[{"severity":"important","message":"missing guard"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"runner", "review-verdict", path}, &out, &errBuf); code != 0 {
		t.Fatalf("JSON review: exit %d, want 0 (stderr=%q)", code, errBuf.String())
	}
	if got := out.String(); got != "{\"findings\":[{\"severity\":\"important\",\"message\":\"missing guard\"}]}\n" {
		t.Fatalf("JSON review output = %q", got)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("JSON review: unexpected stderr %q", errBuf.String())
	}
}

func TestRunnerFindingCommandsAcceptSecondLookJSONEnvelope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.txt")
	verdict := `{"findings":[{"severity":"important","message":"missing guard"}]}`
	if err := os.WriteFile(path, []byte("\n## Second look\n\n"+verdict), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		command string
		want    string
		code    int
	}{
		{command: "has-important", code: 0},
		{command: "important-findings", code: 0, want: "missing guard\n"},
	} {
		var out, errBuf bytes.Buffer
		if code := Run([]string{"runner", tc.command, path}, &out, &errBuf); code != tc.code {
			t.Fatalf("%s: exit %d, want %d (stderr=%q)", tc.command, code, tc.code, errBuf.String())
		}
		if out.String() != tc.want || errBuf.Len() != 0 {
			t.Fatalf("%s: stdout=%q stderr=%q", tc.command, out.String(), errBuf.String())
		}
	}

	if err := os.WriteFile(path, []byte("\n## Second look\n\nLooks good, no findings."), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"has-important", "important-findings"} {
		var out, errBuf bytes.Buffer
		if code := Run([]string{"runner", command, path}, &out, &errBuf); code != 1 {
			t.Fatalf("%s prose: exit %d, want 1", command, code)
		}
		if out.Len() != 0 || !strings.Contains(errBuf.String(), "review failed") {
			t.Fatalf("%s prose: stdout=%q stderr=%q", command, out.String(), errBuf.String())
		}
	}
}

func TestRunnerFindingsReadOnlyLegacyEnvelope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.json")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("\n## Second look\n\n{\"findings\":[{\"severity\":\"important\",\"message\":\"rounding\"}]}")
	var out, errBuf bytes.Buffer
	if code := Run([]string{"runner", "has-important", path}, &out, &errBuf); code != 0 {
		t.Fatalf("envelope important: exit %d: %s", code, errBuf.String())
	}
	if code := Run([]string{"runner", "important-findings", path}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "rounding") {
		t.Fatalf("envelope findings: exit %d stdout=%q stderr=%q", code, out.String(), errBuf.String())
	}
	write("\n## Second look\n\n{\"findings\":[]} extra")
	if code := Run([]string{"runner", "has-important", path}, &out, &errBuf); code != 1 {
		t.Fatalf("trailing prose: exit %d, want 1", code)
	}
}

func TestRunnerReviewVerdictRejectsUnicodeCaseFoldDuplicates(t *testing.T) {
	for _, data := range []string{
		`{"findings":[{"severity":"important","message":"must fix"}],"findingſ":[]}`,
		`{"findings":[{"severity":"important","ſeverity":"nit","message":"must fix"}]}`,
	} {
		path := filepath.Join(t.TempDir(), "review.json")
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		var out, errBuf bytes.Buffer
		if code := Run([]string{"runner", "review-verdict", path}, &out, &errBuf); code != 1 || out.Len() != 0 || !strings.Contains(errBuf.String(), "review failed") {
			t.Fatalf("Unicode duplicate %q: exit=%d stdout=%q stderr=%q", data, code, out.String(), errBuf.String())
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

func TestReleaseBadArgs(t *testing.T) {
	cases := [][]string{
		{"release"},
		{"release", "--unknown"},
		{"release", "--dry-run", "--repo"},
		{"release", "--dry-run", "--version"},
		{"release", "--dry-run", "--revision"},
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
