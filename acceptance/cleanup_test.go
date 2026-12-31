package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCleanupDryRunLeavesRemoteAndCheckoutUntouched(t *testing.T) {
	f := newFixture(t, "main")
	if err := copyTree(filepath.Join(repoRoot(), "scripts"), filepath.Join(f.project, "scripts")); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(filepath.Join(repoRoot(), ".agents"), filepath.Join(f.project, ".agents")); err != nil {
		t.Fatal(err)
	}
	f.addProjectFile(t, "scripts/check.sh", "#!/bin/sh\necho ok\n")
	f.addProjectFile(t, "scripts/try.sh", "#!/bin/sh\necho ok\n")
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "base")
	gitRun(t, f.project, "push", "-q", "origin", "HEAD")
	gitRun(t, f.project, "remote", "set-head", "origin", "-a")
	before := string(gitRun(t, f.project, "ls-remote", "origin", "refs/heads/main"))

	entry := shellEntryPoint(f.project)
	_, err := entry.run(context.Background(), f.baseEnv(map[string]string{"DRY": "1"}), "upkeep", "cleanup")
	if err != nil {
		t.Fatalf("cleanup dry run exited %d", shellStatus(err))
	}
	after := string(gitRun(t, f.project, "ls-remote", "origin", "refs/heads/main"))
	if before != after {
		t.Fatal("cleanup dry run changed the remote branch")
	}
	if _, err := os.Stat(filepath.Join(f.hub, "gh.log")); err == nil {
		if info, statErr := os.Stat(filepath.Join(f.hub, "gh.log")); statErr == nil && info.Size() != 0 {
			t.Fatal("cleanup dry run contacted GitHub")
		}
	}
	status := gitRun(t, f.project, "status", "--porcelain")
	if len(status) != 0 {
		t.Fatalf("cleanup dry run left project files: %q", status)
	}
}

func TestCleanupDryRunRejectsExplicitTicket(t *testing.T) {
	f := newFixture(t, "main")
	if err := copyTree(filepath.Join(repoRoot(), "scripts"), filepath.Join(f.project, "scripts")); err != nil {
		t.Fatal(err)
	}
	entry := shellEntryPoint(f.project)
	_, err := entry.run(context.Background(), f.baseEnv(map[string]string{"DRY": "1"}), "upkeep", "ticket", "1")
	if shellStatus(err) != 2 {
		t.Fatalf("explicit ticket in dry-run exited %d, want 2", shellStatus(err))
	}
}

func copyTree(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
