package testutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixtureHelpersAndNegativeCases(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	if err := InitGitRepo(dir, "main"); err != nil {
		t.Fatalf("InitGitRepo: %v", err)
	}
	p, err := WriteExecutable(dir, "probe.sh", "#!/bin/sh\necho ok\n")
	if err != nil {
		t.Fatalf("WriteExecutable: %v", err)
	}
	if fi, err := os.Stat(p); err != nil || fi.Mode()&0o111 == 0 {
		t.Fatalf("probe.sh not executable: err=%v mode=%v", err, fi.Mode())
	}

	// JSON string field extraction + negative cases
	v, err := ReadJSONStringField([]byte(`{"default_branch":"trunk","count":2}`), "default_branch")
	if err != nil || v != "trunk" {
		t.Fatalf("ReadJSONStringField got (%q, %v)", v, err)
	}
	for name, raw := range map[string]struct {
		json  string
		field string
	}{
		"bad_json":   {"{", "a"},
		"missing":    {`{"a":"b"}`, "c"},
		"not_string": {`{"n":42}`, "n"},
	} {
		if _, err := ReadJSONStringField([]byte(raw.json), raw.field); err == nil {
			t.Fatalf("%s: expected error", name)
		}
	}

	// Markdown section extraction + missing heading negative case
	md := "# Top\n\n## Alpha\nline 1\n### Sub\nline 2\n## Beta\nother\n"
	sec, err := ExtractMarkdownSection([]byte(md), "Alpha")
	if err != nil || !strings.Contains(sec, "line 1") || !strings.Contains(sec, "line 2") || strings.Contains(sec, "other") {
		t.Fatalf("ExtractMarkdownSection got %q err=%v", sec, err)
	}
	if _, err := ExtractMarkdownSection([]byte(md), "Missing"); err == nil {
		t.Fatal("expected error for missing heading")
	}

	if got := CountLines([]byte("a\nb\nc\n")); got != 3 {
		t.Fatalf("CountLines = %d, want 3", got)
	}

	// Legacy interpreter detector catches exec.Command("perl" / "jq") and ignores comments.
	sample := "// exec.Command(\"perl\", \"-e\", \"1\")\ncmd := exec.Command(\"jq\", \".\")\ncmd2 := exec.Command(\"perl\", \"-c\")\n"
	lines := FindLegacyInterpreterCalls([]byte(sample))
	if len(lines) != 2 || lines[0] != 2 || lines[1] != 3 {
		t.Fatalf("FindLegacyInterpreterCalls = %v, want [2 3]", lines)
	}
}
