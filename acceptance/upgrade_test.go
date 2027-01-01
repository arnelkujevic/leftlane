package acceptance

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/testutil"
)

type upgradeFixture struct {
	kit     string
	project string
	entry   entryPoint
}

func newUpgradeFixture(t *testing.T) *upgradeFixture {
	t.Helper()
	root := t.TempDir()
	kit := filepath.Join(root, "kit")
	project := filepath.Join(root, "project with spaces")
	for _, dir := range []string{kit, project} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, script := range []string{"snapshot.sh", "update.sh"} {
		data, err := os.ReadFile(filepath.Join(repoRoot(), script))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, kit, script, string(data), 0o755)
	}
	writeFile(t, kit, "VERSION", "0.1.0\n", 0o644)
	for path, content := range map[string]string{
		"scripts/limit":      "#!/bin/sh\necho old limit\n",
		"scripts/stop.sh":    "#!/bin/sh\necho old stop\n",
		"scripts/agent":      "old agent\n",
		"scripts/check.sh":   "echo project check\n",
		".githooks/pre-push": "#!/bin/sh\necho old hook\n",
		".agents/guide.md":   "old guide\n",
		"opencode.json":      "old config\n",
	} {
		mode := os.FileMode(0o644)
		if path == "scripts/limit" || path == "scripts/stop.sh" || path == ".githooks/pre-push" {
			mode = 0o755
		}
		writeFile(t, kit, path, content, mode)
		writeFile(t, project, path, content, mode)
	}
	if err := testutil.InitGitRepo(project, "main"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "install old kit")
	entry := shellEntryPoint(kit)
	if out, err := entry.run(context.Background(), nil, "snapshot", project); err != nil {
		t.Fatalf("initial snapshot failed: exit=%d output=%s", shellStatus(err), out)
	}
	gitRun(t, project, "add", ".agents/installed")
	gitRun(t, project, "commit", "-qm", "record old installation")
	return &upgradeFixture{kit: kit, project: project, entry: entry}
}

func (f *upgradeFixture) upgradeKit(t *testing.T) {
	t.Helper()
	writeFile(t, f.kit, "VERSION", "0.5.0\n", 0o644)
	writeFile(t, f.kit, "scripts/limit", "#!/bin/sh\necho new limit\n", 0o755)
	writeFile(t, f.kit, "scripts/stop.sh", "#!/bin/sh\necho new stop\n", 0o755)
	writeFile(t, f.kit, "scripts/agent", "new agent\n", 0o644)
	writeFile(t, f.kit, ".githooks/pre-push", "#!/bin/sh\necho new hook\n", 0o755)
	writeFile(t, f.kit, ".agents/guide.md", "new guide\n", 0o644)
	writeFile(t, f.kit, "opencode.json", "new config\n", 0o644)
	writeFile(t, f.kit, ".github/PULL_REQUEST_TEMPLATE.md", "new default\n", 0o644)
}

func TestUpgradeSnapshotRejectsPartialHashLists(t *testing.T) {
	f := newUpgradeFixture(t)
	old, err := os.ReadFile(filepath.Join(f.project, ".agents", "installed"))
	if err != nil {
		t.Fatal(err)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	gitWrapper := "#!/bin/sh\n" +
		"if [ \"$1\" = hash-object ]; then\n" +
		"  echo call >>\"$CALLS\"\n" +
		"  case $FAULT in\n" +
		"    fail) exit 1 ;;\n" +
		"    short) exit 0 ;;\n" +
		"    invalid) echo broken; exit 0 ;;\n" +
		"    extra) \"$REAL_GIT\" \"$@\" && echo extra; exit ;;\n" +
		"  esac\n" +
		"fi\nexec \"$REAL_GIT\" \"$@\"\n"
	if _, err := testutil.WriteExecutable(bin, "git", gitWrapper); err != nil {
		t.Fatal(err)
	}
	for _, fault := range []string{"fail", "short", "invalid", "extra"} {
		t.Run(fault, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(f.project, ".agents", "installed"), old, 0o644); err != nil {
				t.Fatal(err)
			}
			calls := filepath.Join(t.TempDir(), "calls")
			env := map[string]string{
				"PATH":     bin + string(os.PathListSeparator) + os.Getenv("PATH"),
				"REAL_GIT": realGit,
				"CALLS":    calls,
				"FAULT":    fault,
			}
			out, runErr := f.entry.run(context.Background(), env, "snapshot", f.project)
			if runErr == nil || shellStatus(runErr) == 0 {
				t.Fatalf("hash fault %s passed: %s", fault, out)
			}
			got, readErr := os.ReadFile(filepath.Join(f.project, ".agents", "installed"))
			if readErr != nil || string(got) != string(old) {
				t.Fatalf("hash fault %s replaced the previous list: %q err=%v", fault, got, readErr)
			}
			leftovers, globErr := filepath.Glob(filepath.Join(f.project, ".agents", "installed.*"))
			if globErr != nil || len(leftovers) != 0 {
				t.Fatalf("hash fault %s left temporary manifests: %v err=%v", fault, leftovers, globErr)
			}
		})
	}
}

func TestUpgradeEmptySnapshotNeedsNoGitHashes(t *testing.T) {
	root := t.TempDir()
	kit := filepath.Join(root, "kit")
	project := filepath.Join(root, "empty project")
	copySnapshotScript(t, kit)
	writeFile(t, kit, "VERSION", "0.1.0\n", 0o644)
	if err := os.MkdirAll(filepath.Join(project, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "bin")
	calls := filepath.Join(t.TempDir(), "git calls")
	if _, err := testutil.WriteExecutable(bin, "git", "#!/bin/sh\necho called >>\"$CALLS\"\nexit 1\n"); err != nil {
		t.Fatal(err)
	}
	out, err := shellEntryPoint(kit).run(context.Background(), map[string]string{
		"PATH":  bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"CALLS": calls,
	}, "snapshot", project)
	if err != nil {
		t.Fatalf("empty snapshot failed: exit=%d output=%s", shellStatus(err), out)
	}
	if got, err := os.ReadFile(filepath.Join(project, ".agents", "installed")); err != nil || string(got) != "Leftlane 0.1.0\n" {
		t.Fatalf("empty installation manifest = %q err=%v", got, err)
	}
	if _, err := os.Stat(calls); !os.IsNotExist(err) {
		t.Fatalf("empty snapshot invoked Git: err=%v", err)
	}
}

func TestUpgradeSnapshotOfEditedFileKeepsKitBaseline(t *testing.T) {
	root := t.TempDir()
	kit := filepath.Join(root, "kit")
	project := filepath.Join(root, "project")
	copySnapshotScript(t, kit)
	writeFile(t, kit, "VERSION", "0.1.0\n", 0o644)
	writeFile(t, kit, "scripts/agent", "kit default\n", 0o644)
	if err := testutil.InitGitRepo(kit, "main"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, project, ".agents/ready", "ready\n", 0o644)
	writeFile(t, project, "scripts/agent", "project edit\n", 0o644)
	entry := shellEntryPoint(kit)
	if out, err := entry.run(context.Background(), nil, "snapshot", project); err != nil {
		t.Fatalf("snapshot failed: exit=%d output=%s", shellStatus(err), out)
	}
	kitHash := strings.TrimSpace(string(gitRun(t, kit, "hash-object", "--no-filters", "scripts/agent")))
	manifest, err := os.ReadFile(filepath.Join(project, ".agents", "installed"))
	if err != nil || !strings.Contains(string(manifest), kitHash+" scripts/agent\n") {
		t.Fatalf("snapshot recorded the project edit instead of kit baseline: %q err=%v", manifest, err)
	}
	shellPrint, shellErr := entry.runFrom(context.Background(), t.TempDir(), nil, "snapshot", "--print", project)
	cliPrint, cliErr := binaryEntryPoint(repoRoot(), kitBinary(t)).runFrom(context.Background(), t.TempDir(), nil, "snapshot", "--kit", kit, "--print", project)
	if shellErr != nil || cliErr != nil || string(shellPrint) != string(cliPrint) { t.Fatal("snapshot --print differs across entry points") }
}

func copySnapshotScript(t *testing.T, kit string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(), "snapshot.sh"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, kit, "snapshot.sh", string(data), 0o755)
}

func TestUpgradeReplacesOnlyUnchangedFilesAndIsIdempotent(t *testing.T) {
	f := newUpgradeFixture(t)
	f.upgradeKit(t)
	writeFile(t, f.project, "scripts/agent", "project agent\n", 0o644)
	if err := os.Remove(filepath.Join(f.project, "opencode.json")); err != nil {
		t.Fatal(err)
	}
	runUpgrade(t, f)
	assertUpgradeFile(t, f, "scripts/stop.sh", "#!/bin/sh\necho new stop\n")
	assertUpgradeFile(t, f, "scripts/agent", "project agent\n")
	assertUpgradeMissing(t, f, "opencode.json")
	assertUpgradeMissing(t, f, ".github/PULL_REQUEST_TEMPLATE.md")
	manifest := string(readUpgradeFile(t, f, ".agents/installed"))
	if !strings.HasPrefix(manifest, "Leftlane 0.5.0\n") || strings.Contains(manifest, "opencode.json") || strings.Contains(manifest, "PULL_REQUEST_TEMPLATE") {
		t.Fatalf("installed list does not reflect the updated project: %q", manifest)
	}
	first := string(readUpgradeFile(t, f, ".agents/installed"))
	out := runUpgrade(t, f)
	if strings.Contains(string(out), "updated  ") {
		t.Fatalf("second update changed files: %s", out)
	}
	assertUpgradeFile(t, f, ".agents/installed", first)
}

func TestUpgradeRollbackIsAtomicAndKeepsProjectWork(t *testing.T) {
	f := newUpgradeFixture(t)
	originalManifest := string(readUpgradeFile(t, f, ".agents/installed"))
	f.upgradeKit(t)
	writeFile(t, f.project, "scripts/agent", "project agent\n", 0o644)
	runUpgrade(t, f)
	postUpdate := string(readUpgradeFile(t, f, "scripts/stop.sh"))
	writeFile(t, f.project, "scripts/stop.sh", "operator edit\n", 0o755)
	manifestBefore := string(readUpgradeFile(t, f, ".agents/installed"))
	refuseUpgrade(t, f, "changed since the update: scripts/stop.sh", "--undo")
	assertUpgradeFile(t, f, "scripts/stop.sh", "operator edit\n")
	assertUpgradeFile(t, f, ".agents/installed", manifestBefore)
	if err := os.Remove(filepath.Join(f.project, "scripts", "stop.sh")); err != nil {
		t.Fatal(err)
	}
	refuseUpgrade(t, f, "changed since the update: scripts/stop.sh", "--undo")
	assertUpgradeMissing(t, f, "scripts/stop.sh")
	writeFile(t, f.project, "scripts/stop.sh", postUpdate, 0o755)
	writeFile(t, f.project, "notes.txt", "unrelated work\n", 0o644)
	gitRun(t, f.project, "add", "notes.txt")
	runUpgrade(t, f, "--undo")
	assertUpgradeFile(t, f, "scripts/stop.sh", "#!/bin/sh\necho old stop\n")
	assertUpgradeFile(t, f, ".agents/installed", originalManifest)
	info, err := os.Stat(filepath.Join(f.project, "scripts", "stop.sh"))
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("rollback did not restore the executable mode: mode=%v err=%v", info, err)
	}
	assertUpgradeFile(t, f, "scripts/agent", "project agent\n")
	if _, err := os.Stat(filepath.Join(f.project, "notes.txt")); err != nil {
		t.Fatalf("rollback removed unrelated work: %v", err)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.project, "diff", "--cached", "--name-only"))); got != "notes.txt" {
		t.Fatalf("rollback changed staged work: %q", got)
	}
}

func TestUpgradeRollbackWaitsForTheBranchThatWasUpdated(t *testing.T) {
	f := newUpgradeFixture(t)
	originalManifest := string(readUpgradeFile(t, f, ".agents/installed"))
	f.upgradeKit(t)
	gitRun(t, f.project, "checkout", "-qb", "update")
	runUpgrade(t, f)
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "update kit")
	gitRun(t, f.project, "checkout", "-q", "main")
	refuseUpgrade(t, f, "nothing to do", "--undo")
	assertUpgradeFile(t, f, "scripts/stop.sh", "#!/bin/sh\necho old stop\n")
	gitRun(t, f.project, "checkout", "-q", "update")
	runUpgrade(t, f, "--undo")
	assertUpgradeFile(t, f, "scripts/stop.sh", "#!/bin/sh\necho old stop\n")
	assertUpgradeFile(t, f, ".agents/installed", originalManifest)
}

func runUpgrade(t *testing.T, f *upgradeFixture, args ...string) []byte {
	t.Helper()
	out, err := f.entry.run(context.Background(), nil, "update", append(args, f.project)...)
	if err != nil {
		t.Fatalf("update %v failed: exit=%d output=%s", args, shellStatus(err), out)
	}
	return out
}

func refuseUpgrade(t *testing.T, f *upgradeFixture, reason string, args ...string) []byte {
	t.Helper()
	out, err := f.entry.run(context.Background(), nil, "update", append(args, f.project)...)
	if err == nil || !strings.Contains(string(out), reason) {
		t.Fatalf("update %v did not refuse: exit=%d output=%s", args, shellStatus(err), out)
	}
	return out
}

func readUpgradeFile(t *testing.T, f *upgradeFixture, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.project, filepath.FromSlash(path)))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func assertUpgradeFile(t *testing.T, f *upgradeFixture, path, want string) {
	t.Helper()
	if got := string(readUpgradeFile(t, f, path)); got != want {
		t.Fatalf("%s = %q, want %q", path, got, want)
	}
}

func assertUpgradeMissing(t *testing.T, f *upgradeFixture, path string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(f.project, filepath.FromSlash(path))); !os.IsNotExist(err) {
		t.Fatalf("%s exists after the operation: %v", path, err)
	}
}
