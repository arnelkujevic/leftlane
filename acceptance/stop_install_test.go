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
	kit, version, store, trusted, installed := installPinnedTestCLI(t)
	f, entry, env, old := newPinnedStopProject(t, kit, store, version, trusted, installed)
	runStop(t, entry, env, "pin")
	runStop(t, entry, env, "pin")
	if got := stopCheckCount(t, env["CHECK_LOG"]); got != 1 {
		t.Fatalf("pinned clean checks = %d runs, want 1", got)
	}

	assertPinnedPrePushRejectsIntermediateKey(t, f, env, old)
	assertPinnedStopFailsClosed(t, entry, env, installed, filepath.Dir(trusted))
}

func installPinnedTestCLI(t *testing.T) (string, string, string, string, string) {
	t.Helper()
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
	return kit, version, store, trusted, strings.TrimSpace(string(installedOutput))
}

func newPinnedStopProject(t *testing.T, kit, store, version, trusted, installed string) (*fixture, entryPoint, map[string]string, string) {
	t.Helper()
	f := newFixture(t, "main")
	config, err := os.ReadFile(filepath.Join(repoRoot(), "leftlane.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(config, &settings); err != nil {
		t.Fatal(err)
	}
	settings["check"] = []string{"sh", "scripts/check.sh"}
	settings["try"] = []string{"sh", "scripts/try.sh"}
	config, err = json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.project, "leftlane.json", string(config), 0o644)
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
	writeFile(t, f.project, "scripts/try.sh", "#!/bin/sh\nexit 0\n", 0o755)
	copyFile(t, installed, filepath.Join(f.project, "leftlane"))
	copyFile(t, filepath.Join(repoRoot(), ".githooks", "pre-push"), filepath.Join(f.project, ".git", "hooks", "pre-push"))
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "base")
	old := strings.TrimSpace(string(gitRun(t, f.project, "rev-parse", "HEAD")))
	pin := strings.Join([]string{kit, store, version, trusted}, "\n") + "\n"
	writeFile(t, f.project, ".git/agent-cli", pin, 0o600)
	env := f.baseEnv(map[string]string{"CHECK_LOG": filepath.Join(f.hub, "checks")})
	return f, shellEntryPoint(f.project), env, old
}

func assertPinnedPrePushRejectsIntermediateKey(t *testing.T, f *fixture, env map[string]string, old string) {
	t.Helper()
	cases := []struct {
		name    string
		content []byte
		reject  bool
	}{
		{name: "project token", content: []byte("sk-proj-" + strings.Repeat("0", 20) + "\n"), reject: true},
		{name: "GitHub OAuth token", content: []byte("gho_" + strings.Repeat("0", 20) + "\n"), reject: true},
		{name: "binary token", content: append([]byte{'a', 0, 'b', '\n'}, []byte("ghp_"+strings.Repeat("0", 20))...), reject: true},
		{name: "private key", content: []byte(strings.Join([]string{"-----BEGIN", "PRIVATE", "KEY-----\nMIIE\n"}, " ")), reject: true},
		{name: "ordinary binary", content: []byte{'a', 0, 'b', '\n'}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gitRun(t, f.project, "reset", "--hard", old)
			t.Cleanup(func() { gitRun(t, f.project, "reset", "--hard", old) })
			if err := os.WriteFile(filepath.Join(f.project, "marker"), tc.content, 0o644); err != nil {
				t.Fatal(err)
			}
			gitRun(t, f.project, "add", "marker")
			gitRun(t, f.project, "commit", "-qm", "test marker")
			head := strings.TrimSpace(string(gitRun(t, f.project, "rev-parse", "HEAD")))
			refs := strings.Join([]string{"refs/heads/topic", head, "refs/heads/topic", old}, " ") + "\n"
			hook := proc.Command(filepath.Join(f.project, ".git", "hooks", "pre-push"), "origin", "unused")
			hook.Dir = f.project
			hook.Env = mergedEnv(os.Environ(), env)
			hook.Stdin = strings.NewReader(refs)
			output, err := hook.CombinedOutput()
			if tc.reject {
				if err == nil || !strings.Contains(string(output), "key in commit") {
					t.Fatalf("pre-push for %s = %v, output %s; want key rejection", tc.name, err, output)
				}
			} else if err != nil {
				t.Fatalf("pre-push rejected %s: %v, output %s", tc.name, err, output)
			}
		})
	}
}

func assertPinnedStopFailsClosed(t *testing.T, entry entryPoint, env map[string]string, installed, temp string) {
	t.Helper()
	if err := os.Rename(installed, filepath.Join(temp, "away")); err != nil {
		t.Fatal(err)
	}
	cmd := entry.command(context.Background(), "stop")
	cmd.Dir = entry.root
	cmd.Env = mergedEnv(os.Environ(), env)
	cmd.Stdin = bytes.NewBufferString(`{"session_id":"pin","stop_hook_active":false}`)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatalf("pinned stop without installed CLI succeeded: %s", stdout.String())
	}
	var reply stopReply
	if err := json.Unmarshal(stdout.Bytes(), &reply); err != nil {
		t.Fatalf("pinned stop returned invalid JSON: %v; stderr: %s", err, stderr.String())
	}
	if reply.Decision != "block" || !strings.Contains(reply.Reason, "agent-cli") {
		t.Fatalf("pinned stop without CLI = %+v, stderr %s; want fail-closed block", reply, stderr.String())
	}
}
