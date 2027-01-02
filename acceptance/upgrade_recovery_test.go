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
	runUpgrade(t, f)
	assertUpgradeFile(t, f, "scripts/limit", "#!/bin/sh\necho new limit\n")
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

func TestUpgradeBrokenHookBlocksPushUntilRollback(t *testing.T) {
	f := newUpgradeFixture(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitRun(t, t.TempDir(), "init", "--bare", "-q", "-b", "main", remote)
	gitRun(t, f.project, "remote", "add", "origin", remote)
	gitRun(t, f.project, "push", "-q", "origin", "main")
	gitRun(t, f.project, "remote", "set-head", "origin", "main")
	gitRun(t, f.project, "checkout", "-qb", "update")
	gitRun(t, f.project, "commit", "-q", "--allow-empty", "-m", "something to push")
	f.upgradeKit(t)
	writeFile(t, f.kit, ".githooks/pre-push", "#!/bin/sh\nif then\n", 0o755)
	runUpgrade(t, f)
	gitRun(t, f.project, "commit", "-qam", "install broken hook update")
	updatedHead := strings.TrimSpace(string(gitRun(t, f.project, "rev-parse", "HEAD")))
	copyFile(t, filepath.Join(f.project, ".githooks", "pre-push"), filepath.Join(f.project, ".git", "hooks", "pre-push"))
	if out, err := pushHookBranch(f.project, "topic"); err == nil {
		t.Fatalf("broken installed hook allowed a branch push: %s", out)
	}
	runUpgrade(t, f, "--undo")
	if got := strings.TrimSpace(string(gitRun(t, f.project, "rev-parse", "HEAD"))); got != updatedHead {
		t.Fatal("rollback changed the update commit")
	}
	if out, err := pushHookBranch(f.project, "topic"); err != nil {
		t.Fatalf("restored hook rejected a branch push: %v\n%s", err, out)
	}
	if _, err := proc.Command("git", "--git-dir", remote, "rev-parse", "refs/heads/topic").Output(); err != nil {
		t.Fatalf("restored hook did not publish the branch: %v", err)
	}
}

func pushHookBranch(project, branch string) ([]byte, error) {
	cmd := proc.Command("git", "push", "-q", "origin", "HEAD:refs/heads/"+branch)
	cmd.Dir = project
	cmd.Env = mergedEnv(os.Environ(), map[string]string{
		"GIT_CONFIG_GLOBAL":   "/dev/null",
		"GIT_TERMINAL_PROMPT": "0",
	})
	return cmd.CombinedOutput()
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
	baselineAgent, err := os.ReadFile(filepath.Join(project, "scripts", "agent"))
	if err != nil {
		t.Fatal(err)
	}
	env := pinnedEnv(resolver, store, pin)
	offlinePath, toolHits := upgradeSentinelPath(t)
	env["PATH"] = offlinePath
	env["TOOL_HITS"] = toolHits
	workDir := t.TempDir()
	if out, err := entry.runFrom(context.Background(), workDir, env, "snapshot", "--print", project); err != nil {
		t.Fatalf("pinned snapshot failed without development tools: exit=%d output=%s", shellStatus(err), out)
	}
	if out, err := entry.runFrom(context.Background(), workDir, env, "update", project); err != nil {
		t.Fatalf("pinned update failed: exit=%d output=%s", shellStatus(err), out)
	}
	if got, err := os.ReadFile(filepath.Join(project, "scripts", "agent")); err != nil || string(got) != "updated agent default\n" {
		t.Fatalf("pinned update did not install its kit default: %q err=%v", got, err)
	}
	if out, err := entry.runFrom(context.Background(), workDir, env, "update", "--undo", project); err != nil {
		t.Fatalf("pinned rollback failed: exit=%d output=%s", shellStatus(err), out)
	}
	if got, err := os.ReadFile(filepath.Join(project, "scripts", "agent")); err != nil || string(got) != string(baselineAgent) {
		t.Fatalf("pinned rollback did not restore the default: %q err=%v", got, err)
	}
	assertPinnedWrapperRefusesExternalLink(t, entry, kit, project, workDir, env)
	assertMissingPinnedUpgradeRefused(t, entry, project, resolver, store, workDir)
	if got, readErr := os.ReadFile(filepath.Join(project, "scripts", "agent")); readErr != nil || string(got) != string(baselineAgent) {
		t.Fatalf("missing pin changed project files: %q err=%v", got, readErr)
	}
	if got, readErr := os.ReadFile(filepath.Join(project, "scripts", "check.sh")); readErr != nil || string(got) != "#!/bin/sh\necho project check\n" {
		t.Fatalf("packaged update changed the project check: %q err=%v", got, readErr)
	}
	if hits, err := os.ReadFile(toolHits); err == nil && len(strings.TrimSpace(string(hits))) > 0 {
		t.Fatalf("packaged upgrade invoked a development tool: %s", hits)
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
	args := []string{"-Rp", "VERSION", "leftlane", "leftlane.pin", "leftlane.json", "snapshot.sh", "update.sh", "scripts", ".githooks", ".agents", ".github", ".claude", ".codex", ".gemini", "opencode.json", kit + string(filepath.Separator)}
	cmd := proc.Command("cp", args...)
	cmd.Dir = repoRoot()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("copy kit: %v\n%s", err, out)
	}
	return kit
}

func upgradeSentinelPath(t *testing.T) (string, string) {
	t.Helper()
	bin := t.TempDir()
	hits := filepath.Join(t.TempDir(), "tool hits")
	for _, name := range []string{"go", "perl", "jq", "leftlane"} {
		writeFile(t, bin, name, "#!/bin/sh\necho "+name+" >>\"$TOOL_HITS\"\nexit 99\n", 0o755)
	}
	for _, name := range []string{"sh", "git", "dirname", "cat"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatalf("find %s for the offline path: %v", name, err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	return bin, hits
}
