package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckAcceptanceNamesBrokenLinkAndKey(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	writeFile(t, f.project, "doc.md", "[bad](missing.md)\n", 0o644)
	writeFile(t, f.project, "token.txt", "ghp_"+strings.Repeat("0", 20)+"\n", 0o644)
	gitRun(t, f.project, "add", "-A")

	output, err := entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) == 0 {
		t.Fatalf("check accepted a broken link and key: %s", output)
	}
	for _, path := range []string{"doc.md", "token.txt"} {
		if !strings.Contains(string(output), path) {
			t.Errorf("check output omitted %q: %s", path, output)
		}
	}
}

func TestCheckAcceptanceResolvesAgentLinks(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	writeFile(t, f.project, "present.md", "present\n", 0o644)
	writeFile(t, f.project, ".agents/note.md", "[sibling](sibling.md)\n", 0o644)
	writeFile(t, f.project, ".agents/sibling.md", "sibling\n", 0o644)
	writeFile(t, f.project, ".agents/note2.md", "[root](present.md)\n", 0o644)
	gitRun(t, f.project, "add", "-A")

	output, err := entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) != 0 {
		t.Fatalf("check rejected valid root and .agents links: %v\n%s", err, output)
	}
	writeFile(t, f.project, ".agents/note.md", "[bad](missing.md)\n", 0o644)
	output, err = entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) == 0 || !strings.Contains(string(output), ".agents/note.md: missing.md does not exist") {
		t.Fatalf("check result for broken .agents link = %v, %s", err, output)
	}
}

func newCheckAcceptanceFixture(t *testing.T) (*fixture, entryPoint) {
	t.Helper()
	f := newFixture(t, "main")
	for _, name := range []string{"check.sh", "limit"} {
		source := filepath.Join(repoRoot(), "scripts", name)
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, f.project, filepath.Join("scripts", name), string(data), 0o755)
	}
	copyFile(t, filepath.Join(repoRoot(), ".githooks", "pre-push"), filepath.Join(f.project, ".githooks", "pre-push"))
	writeFile(t, f.project, "scripts/agent", "#!/bin/sh\n", 0o755)
	for _, name := range []string{"verify", "land", "stop", "upkeep", "policy"} {
		writeFile(t, f.project, filepath.Join("tests", name+".test.sh"), "#!/bin/sh\necho ok\n", 0o755)
	}
	return f, shellEntryPoint(f.project)
}
