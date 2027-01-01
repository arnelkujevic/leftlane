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
	writeFile(t, kit, "VERSION", "0.1.0\n", 0o644)
	if err := testutil.InitGitRepo(project, "main"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, project, "add", "-A")
	gitRun(t, project, "commit", "-qm", "install old kit")
	entry := shellEntryPoint(kit)
	if out, err := entry.run(context.Background(), nil, "snapshot", project); err != nil {
		t.Fatalf("initial snapshot failed: exit=%d output=%s", shellStatus(err), out)
	}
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

func TestUpgradeReplacesOnlyUnchangedFilesAndIsIdempotent(t *testing.T) {
	f := newUpgradeFixture(t)
	f.upgradeKit(t)
	writeFile(t, f.project, "scripts/agent", "project agent\n", 0o644)
	if err := os.Remove(filepath.Join(f.project, "opencode.json")); err != nil {
		t.Fatal(err)
	}
	out, err := f.entry.run(context.Background(), nil, "update", f.project)
	if err != nil {
		t.Fatalf("update failed: exit=%d output=%s", shellStatus(err), out)
	}
	if got, err := os.ReadFile(filepath.Join(f.project, "scripts", "stop.sh")); err != nil || string(got) != "#!/bin/sh\necho new stop\n" {
		t.Fatalf("unchanged default was not updated: %q err=%v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(f.project, "scripts", "agent")); err != nil || string(got) != "project agent\n" {
		t.Fatalf("project edit was replaced: %q err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(f.project, "opencode.json")); !os.IsNotExist(err) {
		t.Fatalf("deleted project file was restored: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(f.project, ".github", "PULL_REQUEST_TEMPLATE.md")); !os.IsNotExist(err) {
		t.Fatalf("new kit file was copied into the project: err=%v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(f.project, ".agents", "installed"))
	if err != nil || !strings.HasPrefix(string(manifest), "Leftlane 0.5.0\n") || strings.Contains(string(manifest), "opencode.json") || strings.Contains(string(manifest), "PULL_REQUEST_TEMPLATE") {
		t.Fatalf("installed list does not reflect the updated project: %q err=%v", manifest, err)
	}
	first, err := os.ReadFile(filepath.Join(f.project, ".agents", "installed"))
	if err != nil {
		t.Fatal(err)
	}
	out, err = f.entry.run(context.Background(), nil, "update", f.project)
	if err != nil || strings.Contains(string(out), "updated  ") {
		t.Fatalf("second update changed files: exit=%d output=%s", shellStatus(err), out)
	}
	second, err := os.ReadFile(filepath.Join(f.project, ".agents", "installed"))
	if err != nil || string(second) != string(first) {
		t.Fatalf("second update changed the manifest: %q err=%v", second, err)
	}
}

func TestUpgradeRollbackIsAtomicAndKeepsProjectWork(t *testing.T) {
	f := newUpgradeFixture(t)
	f.upgradeKit(t)
	writeFile(t, f.project, "scripts/agent", "project agent\n", 0o644)
	if out, err := f.entry.run(context.Background(), nil, "update", f.project); err != nil {
		t.Fatalf("update failed: exit=%d output=%s", shellStatus(err), out)
	}
	postUpdate, err := os.ReadFile(filepath.Join(f.project, "scripts", "stop.sh"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.project, "scripts/stop.sh", "operator edit\n", 0o755)
	manifestBefore, err := os.ReadFile(filepath.Join(f.project, ".agents", "installed"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.entry.run(context.Background(), nil, "update", "--undo", f.project)
	if err == nil || !strings.Contains(string(out), "changed since the update: scripts/stop.sh") {
		t.Fatalf("rollback did not stop at an edited file: exit=%d output=%s", shellStatus(err), out)
	}
	if got, readErr := os.ReadFile(filepath.Join(f.project, "scripts", "stop.sh")); readErr != nil || string(got) != "operator edit\n" {
		t.Fatalf("failed rollback changed the operator file: %q err=%v", got, readErr)
	}
	if got, readErr := os.ReadFile(filepath.Join(f.project, ".agents", "installed")); readErr != nil || string(got) != string(manifestBefore) {
		t.Fatalf("failed rollback changed the installed list: %q err=%v", got, readErr)
	}
	writeFile(t, f.project, "scripts/stop.sh", string(postUpdate), 0o755)
	writeFile(t, f.project, "notes.txt", "unrelated work\n", 0o644)
	gitRun(t, f.project, "add", "notes.txt")
	out, err = f.entry.run(context.Background(), nil, "update", "--undo", f.project)
	if err != nil {
		t.Fatalf("rollback failed: exit=%d output=%s", shellStatus(err), out)
	}
	if got, readErr := os.ReadFile(filepath.Join(f.project, "scripts", "stop.sh")); readErr != nil || string(got) != "#!/bin/sh\necho old stop\n" {
		t.Fatalf("rollback did not restore old default: %q err=%v", got, readErr)
	}
	if got, readErr := os.ReadFile(filepath.Join(f.project, "scripts", "agent")); readErr != nil || string(got) != "project agent\n" {
		t.Fatalf("rollback lost project edit: %q err=%v", got, readErr)
	}
	if _, err := os.Stat(filepath.Join(f.project, "notes.txt")); err != nil {
		t.Fatalf("rollback removed unrelated work: %v", err)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.project, "diff", "--cached", "--name-only"))); got != "notes.txt" {
		t.Fatalf("rollback changed staged work: %q", got)
	}
}

func TestUpgradeInterruptedUpdateCanBeTakenBack(t *testing.T) {
	f := newUpgradeFixture(t)
	f.upgradeKit(t)
	realCP, err := exec.LookPath("cp")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	copyWrapper := "#!/bin/sh\n" +
		"if [ \"$1\" = -p ]; then\n" +
		"  case $2 in \"$KIT\"/*)\n" +
		"    n=$(cat \"$COPIES\" 2>/dev/null || echo 0)\n" +
		"    n=$((n + 1)); echo $n >\"$COPIES\"\n" +
		"    if [ $n -eq 3 ]; then : >\"$3\"; echo 'no space left on device' >&2; exit 1; fi\n" +
		"    ;;\n" +
		"  esac\n" +
		"fi\nexec \"$REAL_CP\" \"$@\"\n"
	if _, err := testutil.WriteExecutable(bin, "cp", copyWrapper); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"PATH":    bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"REAL_CP": realCP,
		"KIT":     f.kit,
		"COPIES":  filepath.Join(t.TempDir(), "copies"),
	}
	out, err := f.entry.run(context.Background(), env, "update", f.project)
	if err == nil || !strings.Contains(string(out), "broke off, take it back") {
		t.Fatalf("interrupted update did not leave recovery guidance: exit=%d output=%s", shellStatus(err), out)
	}
	if got, readErr := os.ReadFile(filepath.Join(f.project, ".agents", "installed")); readErr != nil || !strings.HasPrefix(string(got), "Leftlane 0.1.0\n") {
		t.Fatalf("interrupted update advanced the installed list: %q err=%v", got, readErr)
	}
	out, err = f.entry.run(context.Background(), nil, "update", f.project)
	if err == nil || !strings.Contains(string(out), "take it back first") {
		t.Fatalf("unfinished update was retried: exit=%d output=%s", shellStatus(err), out)
	}
	writeFile(t, f.project, "scripts/agent", "old agent\n", 0o644)
	out, err = f.entry.run(context.Background(), nil, "update", "--undo", f.project)
	if err != nil {
		t.Fatalf("interrupted update could not be taken back: exit=%d output=%s", shellStatus(err), out)
	}
	for path, want := range map[string]string{
		"scripts/limit":      "#!/bin/sh\necho old limit\n",
		"scripts/stop.sh":    "#!/bin/sh\necho old stop\n",
		"scripts/agent":      "old agent\n",
		".githooks/pre-push": "#!/bin/sh\necho old hook\n",
	} {
		if got, readErr := os.ReadFile(filepath.Join(f.project, filepath.FromSlash(path))); readErr != nil || string(got) != want {
			t.Fatalf("recovery did not restore %s: %q err=%v", path, got, readErr)
		}
	}
}

func TestUpgradeKeepsInternalFileLinksDuringUpdateAndRollback(t *testing.T) {
	f := newUpgradeFixture(t)
	writeFile(t, f.project, "limit-target", "#!/bin/sh\necho old limit\n", 0o755)
	if err := os.Remove(filepath.Join(f.project, "scripts", "limit")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../limit-target", filepath.Join(f.project, "scripts", "limit")); err != nil {
		t.Fatal(err)
	}
	f.upgradeKit(t)
	out, err := f.entry.run(context.Background(), nil, "update", f.project)
	if err != nil {
		t.Fatalf("update failed: exit=%d output=%s", shellStatus(err), out)
	}
	link := filepath.Join(f.project, "scripts", "limit")
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("update replaced the project's link: info=%v err=%v", info, err)
	}
	if got, err := os.ReadFile(filepath.Join(f.project, "limit-target")); err != nil || string(got) != "#!/bin/sh\necho new limit\n" {
		t.Fatalf("update did not write through the internal link: %q err=%v", got, err)
	}
	out, err = f.entry.run(context.Background(), nil, "update", "--undo", f.project)
	if err != nil {
		t.Fatalf("rollback failed: exit=%d output=%s", shellStatus(err), out)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("rollback replaced the project's link: info=%v err=%v", info, err)
	}
	if got, err := os.ReadFile(filepath.Join(f.project, "limit-target")); err != nil || string(got) != "#!/bin/sh\necho old limit\n" {
		t.Fatalf("rollback did not restore link target: %q err=%v", got, err)
	}
}
