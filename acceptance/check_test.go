package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckAcceptanceNamesBrokenLinkAndKey(t *testing.T) {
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
	writeFile(t, f.project, "doc.md", "[bad](missing.md)\n", 0o644)
	writeFile(t, f.project, "token.txt", "ghp_"+strings.Repeat("0", 20)+"\n", 0o644)
	gitRun(t, f.project, "add", "-A")

	entry := shellEntryPoint(f.project)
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
