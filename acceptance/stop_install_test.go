package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

func TestStopAcceptancePinnedHooksUseInstalledCLI(t *testing.T) {
	ctx := context.Background()
	kit := kitBinary(t)
	temp := t.TempDir()
	dist := binaryEntryPoint(repoRoot(), kit)
	pkgOutput, err := dist.run(ctx, nil, "dist", "stage", temp)
	if err != nil {
		t.Fatalf("stage CLI package: %v\n%s", err, pkgOutput)
	}
	pkg := strings.TrimSpace(string(pkgOutput))
	versionBytes, err := os.ReadFile(filepath.Join(repoRoot(), "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	version := strings.TrimSpace(string(versionBytes))
	trusted := filepath.Join(temp, "trusted")
	checksums, err := os.ReadFile(filepath.Join(pkg, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trusted, checksums, 0o600); err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(temp, "private store")
	if err := os.MkdirAll(store, 0o700); err != nil {
		t.Fatal(err)
	}
	installedOutput, err := dist.run(ctx, nil, "dist", "install", pkg, store, version, trusted)
	if err != nil {
		t.Fatalf("install CLI package: %v\n%s", err, installedOutput)
	}
	installed := strings.TrimSpace(string(installedOutput))

	f := newFixture(t, "main")
	for _, name := range []string{"stop.sh", "limit"} {
		source := filepath.Join(repoRoot(), "scripts", name)
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, f.project, filepath.Join("scripts", name), string(data), 0o755)
	}
	writeFile(t, f.project, "scripts/check.sh", `#!/bin/sh
printf 'run\n' >>"$CHECK_LOG"
exit 0
`, 0o755)
	copyFile(t, filepath.Join(repoRoot(), ".githooks", "pre-push"), filepath.Join(f.project, ".git", "hooks", "pre-push"))
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "base")
	writeFile(t, f.project, ".git/agent-cli", strings.Join([]string{kit, store, version, trusted}, "\n")+"\n", 0o600)

	env := f.baseEnv(map[string]string{"CHECK_LOG": filepath.Join(f.hub, "checks")})
	entry := shellEntryPoint(f.project)
	runStop(t, entry, env, "pin")
	runStop(t, entry, env, "pin")
	if got := stopCheckCount(t, env["CHECK_LOG"]); got != 1 {
		t.Fatalf("pinned clean checks = %d runs, want 1", got)
	}

	old := strings.TrimSpace(string(gitRun(t, f.project, "rev-parse", "HEAD")))
	token := "ghp_" + strings.Repeat("0", 20)
	writeFile(t, f.project, "marker", token+"\n", 0o644)
	gitRun(t, f.project, "add", "marker")
	gitRun(t, f.project, "commit", "-qm", "add marker")
	gitRun(t, f.project, "rm", "-q", "marker")
	gitRun(t, f.project, "commit", "-qm", "remove marker")
	head := strings.TrimSpace(string(gitRun(t, f.project, "rev-parse", "HEAD")))
	refs := strings.Join([]string{"refs/heads/topic", head, "refs/heads/topic", old}, " ") + "\n"
	hook := proc.Command(filepath.Join(f.project, ".git", "hooks", "pre-push"), "origin", "unused")
	hook.Dir = f.project
	hook.Env = mergedEnv(os.Environ(), env)
	hook.Stdin = strings.NewReader(refs)
	output, err := hook.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "key in commit") {
		t.Fatalf("pinned pre-push = %v, output %s; want intermediate-key rejection", err, output)
	}

	if err := os.Rename(installed, filepath.Join(temp, "away")); err != nil {
		t.Fatal(err)
	}
	cmd := entry.command(ctx, "stop")
	cmd.Dir = entry.root
	cmd.Env = mergedEnv(os.Environ(), env)
	cmd.Stdin = bytes.NewBufferString(`{"session_id":"pin","stop_hook_active":false}`)
	output, err = cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("pinned stop without installed CLI succeeded: %s", output)
	}
	var reply stopReply
	if err := json.Unmarshal(output, &reply); err != nil {
		t.Fatalf("pinned stop returned invalid JSON: %v\n%s", err, output)
	}
	if reply.Decision != "block" || !strings.Contains(reply.Reason, "agent-cli") {
		t.Fatalf("pinned stop without CLI = %+v, want fail-closed block", reply)
	}
}
