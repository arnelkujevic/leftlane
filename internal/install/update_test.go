package install

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0755); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (string, string) {
	t.Helper()
	kit := filepath.Join(t.TempDir(), "kit [native]")
	root := filepath.Join(t.TempDir(), "target project")
	if err := exec.Command("git", "init", "-q", root).Run(); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(kit, "VERSION"), "0.1.0\n")
	for _, name := range []string{
		"leftlane", "leftlane.pin", "leftlane.json", "scripts/limit", "scripts/stop.sh", "scripts/agent", "scripts/land.sh", "scripts/upkeep.sh", "scripts/resolve-cli.sh",
		".githooks/pre-push", ".agents/ticket.md", ".github/PULL_REQUEST_TEMPLATE.md",
		".github/workflows/copilot-setup-steps.yml", ".github/agents/maintainer.agent.md", ".github/copilot-instructions.md",
		".github/ISSUE_TEMPLATE/task.yml", ".github/ISSUE_TEMPLATE/bug.yml", ".github/ISSUE_TEMPLATE/epic.yml",
		".claude/settings.json", ".codex/config.toml", ".codex/hooks.json", ".codex/rules/default.rules", ".gemini/settings.json", "opencode.json",
	} {
		write(t, filepath.Join(kit, name), "old "+name)
	}
	if err := Setup(kit, root); err != nil {
		t.Fatal(err)
	}
	check(t, filepath.Join(root, "leftlane.json"), "old leftlane.json")
	write(t, filepath.Join(kit, "VERSION"), "0.3.0\n")
	write(t, filepath.Join(kit, "scripts/limit"), "new limit")
	write(t, filepath.Join(kit, "scripts/stop.sh"), "new stop")
	return kit, root
}

func check(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s: got %q, want %q (%v)", path, got, want, err)
	}
}

func removeInstalled(t *testing.T, root string, paths ...string) {
	t.Helper()
	manifest := filepath.Join(root, list)
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		remove := false
		for _, rel := range paths {
			if strings.HasSuffix(line, " "+rel) {
				remove = true
				if err := os.Remove(filepath.Join(root, rel)); err != nil {
					t.Fatal(err)
				}
				break
			}
		}
		if !remove {
			kept = append(kept, line)
		}
	}
	if err := os.WriteFile(manifest, []byte(strings.Join(kept, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Simulate an edit between the first and second replacements.
type interrupt struct {
	t    *testing.T
	path string
}

func (w interrupt) Write(data []byte) (int, error) {
	if bytes.Contains(data, []byte("updated  scripts/limit")) {
		write(w.t, w.path, "concurrent edit")
	}
	return len(data), nil
}

func TestInterruptedUpdate(t *testing.T) {
	kit, root := fixture(t)
	limit, stop := filepath.Join(root, "scripts/limit"), filepath.Join(root, "scripts/stop.sh")
	before, err := os.ReadFile(filepath.Join(root, list))
	if err != nil {
		t.Fatal(err)
	}
	if err := Update(kit, root, false, interrupt{t, stop}); err == nil || !strings.Contains(err.Error(), "--undo") {
		t.Fatalf("expected interruption: %v", err)
	}
	check(t, limit, "new limit")
	check(t, stop, "concurrent edit")
	check(t, filepath.Join(root, list), string(before))
	if err := Update(kit, root, false, io.Discard); err == nil || !strings.Contains(err.Error(), "take it back first") {
		t.Fatalf("retried unfinished update: %v", err)
	}
	if err := Update(kit, root, true, io.Discard); err == nil {
		t.Fatal("overwrote concurrent edit")
	}
	check(t, limit, "new limit")
	write(t, stop, "old scripts/stop.sh")
	if err := Update(kit, root, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	check(t, limit, "old scripts/limit")
	check(t, filepath.Join(root, list), string(before))
	if err := Update(kit, root, true, io.Discard); err == nil {
		t.Fatal("replayed consumed journal")
	}
}

func TestProjectBoundaries(t *testing.T) {
	kit, root := fixture(t)
	checkPath := filepath.Join(root, "scripts/check.sh")
	write(t, checkPath, "old scripts/limit")
	write(t, filepath.Join(kit, "scripts/check.sh"), "not a default")
	manifest := filepath.Join(root, list)
	prior, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	write(t, manifest, string(prior)+blob([]byte("old scripts/limit"), 40)+" scripts/check.sh\n")
	if err := Update(kit, root, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	check(t, checkPath, "old scripts/limit")
	limit := filepath.Join(root, "scripts/limit")
	if err := os.Remove(limit); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("check.sh", limit); err != nil {
		t.Fatal(err)
	}
	if err := Update(kit, root, true, io.Discard); err == nil {
		t.Fatal("followed link to project check")
	}
	check(t, checkPath, "old scripts/limit")
}

func TestRedirectedAgents(t *testing.T) {
	kit, root := fixture(t)
	outside := t.TempDir()
	if err := os.Rename(filepath.Join(root, ".agents"), filepath.Join(root, "saved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, ".agents")); err != nil {
		t.Fatal(err)
	}
	if err := Setup(kit, root); err == nil {
		t.Fatal("followed directory link")
	}
	if files, err := os.ReadDir(outside); err != nil || len(files) != 0 {
		t.Fatal("wrote outside project")
	}
}

func TestUpdateAddsAndUndoRemovesCopilotArtifacts(t *testing.T) {
	kit, root := fixture(t)
	paths := []string{
		".github/workflows/copilot-setup-steps.yml",
		".github/agents/maintainer.agent.md",
		".github/copilot-instructions.md",
	}
	removeInstalled(t, root, paths...)
	for _, rel := range paths {
		write(t, filepath.Join(kit, rel), "new "+rel)
	}
	if err := Update(kit, root, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, rel := range paths {
		check(t, filepath.Join(root, rel), "new "+rel)
	}
	if err := Update(kit, root, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, rel := range paths {
		if _, err := os.Lstat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			t.Fatalf("undo left %s behind: %v", rel, err)
		}
	}
}

func TestUndoPreservesEditedAddedCopilotArtifact(t *testing.T) {
	kit, root := fixture(t)
	rel := ".github/copilot-instructions.md"
	removeInstalled(t, root, rel)
	write(t, filepath.Join(kit, rel), "new template")
	if err := Update(kit, root, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, rel), "project edit")
	if err := Update(kit, root, true, io.Discard); err == nil {
		t.Fatal("undo removed a project edit")
	}
	check(t, filepath.Join(root, rel), "project edit")
}
