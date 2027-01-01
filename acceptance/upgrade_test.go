package acceptance

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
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

func TestUpgradeRefusesExternalLinksWithoutChangingTheirTargets(t *testing.T) {
	f := newUpgradeFixture(t)
	f.upgradeKit(t)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("outside bytes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(f.project, "scripts", "limit")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	out, err := f.entry.run(context.Background(), nil, "update", f.project)
	if err == nil {
		t.Fatalf("update followed an external link: %s", out)
	}
	if got, readErr := os.ReadFile(outside); readErr != nil || string(got) != "outside bytes\n" {
		t.Fatalf("external link target changed: %q err=%v", got, readErr)
	}
}

func TestUpgradeRestoresOnlyTheActiveHookInstalledByTheUpdate(t *testing.T) {
	for _, custom := range []bool{false, true} {
		name := "active hook from update"
		if custom {
			name = "operator hook"
		}
		t.Run(name, func(t *testing.T) {
			f := newUpgradeFixture(t)
			oldHook := filepath.Join(f.project, ".githooks", "pre-push")
			activeHook := filepath.Join(f.project, ".git", "hooks", "pre-push")
			copyFile(t, oldHook, activeHook)
			f.upgradeKit(t)
			if out, err := f.entry.run(context.Background(), nil, "update", f.project); err != nil {
				t.Fatalf("update failed: exit=%d output=%s", shellStatus(err), out)
			}
			if custom {
				if err := os.WriteFile(activeHook, []byte("#!/bin/sh\necho my hook\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			} else {
				copyFile(t, filepath.Join(f.kit, ".githooks", "pre-push"), activeHook)
			}
			out, err := f.entry.run(context.Background(), nil, "update", "--undo", f.project)
			if err != nil {
				t.Fatalf("rollback failed: exit=%d output=%s", shellStatus(err), out)
			}
			got, readErr := os.ReadFile(activeHook)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if custom {
				if string(got) != "#!/bin/sh\necho my hook\n" || !strings.Contains(string(out), "yours    "+activeHook) {
					t.Fatalf("rollback changed or did not name the operator hook: %q output=%s", got, out)
				}
			} else if string(got) != "#!/bin/sh\necho old hook\n" {
				t.Fatalf("rollback did not restore the hook it updated: %q", got)
			}
		})
	}
}

func TestUpgradeKeepsEachMonorepoProjectRollbackSeparate(t *testing.T) {
	f := newUpgradeFixture(t)
	repo := filepath.Join(t.TempDir(), "mono repo")
	first := filepath.Join(repo, "a", "b")
	second := filepath.Join(repo, "a-b")
	for _, project := range []string{first, second} {
		for _, path := range []string{
			"scripts/limit", "scripts/stop.sh", "scripts/agent", "scripts/check.sh",
			".githooks/pre-push", ".agents/guide.md", ".agents/installed", "opencode.json",
		} {
			source := filepath.Join(f.project, filepath.FromSlash(path))
			info, err := os.Stat(source)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, project, path, string(data), info.Mode().Perm())
		}
	}
	if err := testutil.InitGitRepo(repo, "main"); err != nil {
		t.Fatal(err)
	}
	f.upgradeKit(t)
	for _, project := range []string{first, second} {
		if out, err := f.entry.run(context.Background(), nil, "update", project); err != nil {
			t.Fatalf("update %s failed: exit=%d output=%s", project, shellStatus(err), out)
		}
	}
	if out, err := f.entry.run(context.Background(), nil, "update", "--undo", first); err != nil {
		t.Fatalf("rollback first project failed: exit=%d output=%s", shellStatus(err), out)
	}
	if got, err := os.ReadFile(filepath.Join(second, ".agents", "installed")); err != nil || !strings.HasPrefix(string(got), "Leftlane 0.5.0\n") {
		t.Fatalf("first rollback changed the second project: %q err=%v", got, err)
	}
	if out, err := f.entry.run(context.Background(), nil, "update", "--undo", second); err != nil {
		t.Fatalf("rollback second project failed: exit=%d output=%s", shellStatus(err), out)
	}
}

func TestUpgradeSetupKeepsProjectChecks(t *testing.T) {
	project := filepath.Join(t.TempDir(), "fresh project")
	writeFile(t, project, "scripts/check.sh", "#!/bin/sh\necho project check\n", 0o755)
	entry := binaryEntryPoint(repoRoot(), kitBinary(t))
	out, err := entry.run(context.Background(), nil, "setup", "--kit", repoRoot(), project)
	if err != nil {
		t.Fatalf("setup failed: exit=%d output=%s", shellStatus(err), out)
	}
	if got, err := os.ReadFile(filepath.Join(project, "scripts", "check.sh")); err != nil || string(got) != "#!/bin/sh\necho project check\n" {
		t.Fatalf("setup replaced the project check: %q err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(project, "scripts", "agent")); err != nil {
		t.Fatalf("setup did not install kit defaults: %v", err)
	}
}

func TestUpgradeLegacyV010HookAllowsBranchesAndBlocksMain(t *testing.T) {
	const release = "2c2b3b02c366e27e69f1351d035f547bd295abf"
	project := newFixture(t, "main")
	version := gitFileAt(t, release, "VERSION")
	if strings.TrimSpace(string(version)) != "0.1.0" {
		t.Fatalf("legacy release version = %q", version)
	}
	writeFile(t, project.project, "scripts/check.sh", "#!/bin/sh\ngrep -q right app.txt && echo '1 passed'\n", 0o755)
	writeFile(t, project.project, "app.txt", "right\n", 0o644)
	hook := gitFileAt(t, release, ".githooks/pre-push")
	writeFile(t, project.project, ".githooks/pre-push", string(hook), 0o755)
	writeFile(t, project.project, ".git/hooks/pre-push", string(hook), 0o755)
	project.commitAndPush(t, "install v0.1.0")
	gitRun(t, project.project, "remote", "set-head", "origin", "main")
	if _, err := shellEntryPoint(project.project).run(context.Background(), project.baseEnv(nil), "check"); err != nil {
		t.Fatalf("v0.1.0 project check failed: %v", err)
	}
	gitRun(t, project.project, "checkout", "-qb", "update")
	gitRun(t, project.project, "commit", "-q", "--allow-empty", "-m", "something to push")
	branchPush := proc.Command("git", "push", "-q", "origin", "HEAD:refs/heads/try-a")
	branchPush.Dir = project.project
	branchPush.Env = mergedEnv(os.Environ(), map[string]string{"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_TERMINAL_PROMPT": "0"})
	if out, err := branchPush.CombinedOutput(); err != nil {
		t.Fatalf("v0.1.0 hook rejected a topic branch: %v\n%s", err, out)
	}
	mainPush := proc.Command("git", "push", "-q", "origin", "HEAD:refs/heads/main")
	mainPush.Dir = project.project
	mainPush.Env = mergedEnv(os.Environ(), map[string]string{"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_TERMINAL_PROMPT": "0"})
	if out, err := mainPush.CombinedOutput(); err == nil {
		t.Fatalf("v0.1.0 hook allowed direct main push: %s", out)
	}
	if got := strings.TrimSpace(string(gitRun(t, project.remote, "rev-parse", "refs/heads/main"))); got != strings.TrimSpace(string(gitRun(t, project.project, "rev-parse", "main"))) {
		t.Fatal("blocked main push changed the remote branch")
	}
}

func gitFileAt(t *testing.T, revision, path string) []byte {
	t.Helper()
	root := repoRoot()
	commit := proc.Command("git", "cat-file", "-e", revision+"^{commit}")
	commit.Dir = root
	if err := commit.Run(); err != nil {
		fetch := proc.Command("git", "fetch", "-q", "--depth", "1", "origin", revision)
		fetch.Dir = root
		if out, err := fetch.CombinedOutput(); err != nil {
			t.Fatalf("fetch legacy release commit: %v\n%s", err, out)
		}
	}
	show := proc.Command("git", "show", revision+":"+path)
	show.Dir = root
	data, err := show.Output()
	if err != nil {
		t.Fatalf("read %s at %s: %v", path, revision, err)
	}
	return data
}

func TestUpgradeShellWrapperUsesPinnedCLIAndFailsClosed(t *testing.T) {
	resolver, version, store, pin, _ := installPinnedTestCLI(t)
	kit, project, entry := pinnedUpgradeProject(t, resolver, version, store, pin)
	writeFile(t, kit, "scripts/agent", "updated agent default\n", 0o644)
	env := pinnedEnv(resolver, store, pin)
	workDir := t.TempDir()
	if out, err := entry.runFrom(context.Background(), workDir, env, "update", project); err != nil {
		t.Fatalf("pinned update failed: exit=%d output=%s", shellStatus(err), out)
	}
	updated, err := os.ReadFile(filepath.Join(project, "scripts", "agent"))
	if err != nil {
		t.Fatal(err)
	}
	assertPinnedWrapperRefusesExternalLink(t, entry, kit, project, workDir, env)
	assertMissingPinnedUpgradeRefused(t, entry, project, resolver, store, workDir)
	if got, readErr := os.ReadFile(filepath.Join(project, "scripts", "agent")); readErr != nil || string(got) != string(updated) {
		t.Fatalf("missing pin changed project files: %q err=%v", got, readErr)
	}
	if got, readErr := os.ReadFile(filepath.Join(project, "scripts", "check.sh")); readErr != nil || string(got) != "#!/bin/sh\necho project check\n" {
		t.Fatalf("packaged update changed the project check: %q err=%v", got, readErr)
	}
}

func assertPinnedWrapperRefusesExternalLink(t *testing.T, entry entryPoint, kit, project, workDir string, env map[string]string) {
	t.Helper()
	outside := filepath.Join(t.TempDir(), "outside limit")
	limit := filepath.Join(project, "scripts", "limit")
	limitData, err := os.ReadFile(limit)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, limitData, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(limit); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, limit); err != nil {
		t.Fatal(err)
	}
	writeFile(t, kit, "scripts/limit", "updated limit default\n", 0o755)
	out, err := entry.runFrom(context.Background(), workDir, env, "update", project)
	if err == nil {
		t.Fatalf("pinned updater followed an external link: %s", out)
	}
	if got, readErr := os.ReadFile(outside); readErr != nil || string(got) != string(limitData) {
		t.Fatalf("pinned updater changed external link target: %q err=%v", got, readErr)
	}
}

func pinnedUpgradeProject(t *testing.T, resolver, version, store, pin string) (string, string, entryPoint) {
	t.Helper()
	kit := copyUpgradeKit(t)
	writeFile(t, kit, "VERSION", version+"\n", 0o644)
	project := filepath.Join(t.TempDir(), "project")
	writeFile(t, project, "scripts/check.sh", "#!/bin/sh\necho project check\n", 0o755)
	if err := testutil.InitGitRepo(project, "main"); err != nil {
		t.Fatal(err)
	}
	setup := binaryEntryPoint(repoRoot(), resolver)
	if out, err := setup.run(context.Background(), nil, "setup", "--kit", kit, project); err != nil {
		t.Fatalf("setup failed: exit=%d output=%s", shellStatus(err), out)
	}
	entry := shellEntryPoint(kit)
	env := pinnedEnv(resolver, store, pin)
	workDir := t.TempDir()
	printOut, err := entry.runFrom(context.Background(), workDir, env, "snapshot", "--print", project)
	if err != nil {
		t.Fatalf("pinned snapshot failed: exit=%d output=%s", shellStatus(err), printOut)
	}
	installed, err := os.ReadFile(filepath.Join(project, ".agents", "installed"))
	if err != nil || string(printOut) != string(installed) {
		t.Fatalf("pinned snapshot differs from installed list: output=%q installed=%q err=%v", printOut, installed, err)
	}
	return kit, project, entry
}

func pinnedEnv(resolver, store, pin string) map[string]string {
	return map[string]string{
		"LEFTLANE_RESOLVER": resolver,
		"LEFTLANE_STORE":    store,
		"LEFTLANE_PIN":      pin,
	}
}

func assertMissingPinnedUpgradeRefused(t *testing.T, entry entryPoint, project, resolver, store, workDir string) {
	t.Helper()
	env := pinnedEnv(resolver, store, filepath.Join(t.TempDir(), "missing pin"))
	out, err := entry.runFrom(context.Background(), workDir, env, "update", project)
	if err == nil || !strings.Contains(string(out), "previous pin") {
		t.Fatalf("missing pin fell back to another CLI: exit=%d output=%s", shellStatus(err), out)
	}
	out, err = entry.runFrom(context.Background(), workDir, env, "snapshot", "--print", project)
	if err == nil || !strings.Contains(string(out), "previous pin") {
		t.Fatalf("snapshot fell back when the pin was missing: exit=%d output=%s", shellStatus(err), out)
	}
}

func copyUpgradeKit(t *testing.T) string {
	t.Helper()
	kit := filepath.Join(t.TempDir(), "kit")
	if err := os.MkdirAll(kit, 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"-Rp", "VERSION", "snapshot.sh", "update.sh", "scripts", ".githooks", ".agents", ".github", ".claude", ".codex", ".gemini", "opencode.json", kit + string(filepath.Separator)}
	cmd := exec.Command("cp", args...)
	cmd.Dir = repoRoot()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("copy kit: %v\n%s", err, out)
	}
	return kit
}
