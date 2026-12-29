package dist

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDryRunReleaseReproducibleAndRejectsFaults(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	verBytes, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	version := strings.TrimSpace(string(verBytes))
	head, err := gitOut(root, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	head = strings.TrimSpace(head)

	// Two clean builds must produce byte-identical SHA-256 checksums.
	m1, dir1, err := DryRunRelease(ReleaseOptions{RepoDir: root, ExpectedVersion: version, ExpectedRevision: head})
	if err != nil {
		t.Fatalf("first DryRunRelease: %v", err)
	}
	defer os.RemoveAll(dir1)
	m2, dir2, err := DryRunRelease(ReleaseOptions{RepoDir: root, ExpectedVersion: version, ExpectedRevision: head})
	if err != nil {
		t.Fatalf("second DryRunRelease: %v", err)
	}
	defer os.RemoveAll(dir2)
	if m1.SHA256 != m2.SHA256 || m1.SizeBytes != m2.SizeBytes {
		t.Fatalf("builds not reproducible: m1=%+v m2=%+v", m1, m2)
	}
	if err := VerifyStagedCandidate(dir1); err != nil {
		t.Fatalf("VerifyStagedCandidate clean failed: %v", err)
	}
	t.Logf("reproducible candidate: artifact=%s size=%dB sha256=%s build1=%dms build2=%dms", m1.Artifact, m1.SizeBytes, m1.SHA256[:16], m1.BuildMs, m2.BuildMs)

	// Tampered binary bytes MUST fail verification.
	artPath := filepath.Join(dir1, m1.Artifact)
	orig, _ := os.ReadFile(artPath)
	tampered := append([]byte{}, orig...)
	tampered[len(tampered)-1] ^= 0xff
	if err := os.WriteFile(artPath, tampered, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := VerifyStagedCandidate(dir1); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("tampered candidate was not rejected: %v", err)
	}

	// Wrong version & wrong revision MUST fail closed.
	if _, d, err := DryRunRelease(ReleaseOptions{RepoDir: root, ExpectedVersion: "9.9.9"}); err == nil {
		_ = os.RemoveAll(d)
		t.Fatal("expected version mismatch error")
	}
	if _, d, err := DryRunRelease(ReleaseOptions{RepoDir: root, ExpectedRevision: strings.Repeat("0", 40)}); err == nil {
		_ = os.RemoveAll(d)
		t.Fatal("expected revision mismatch error")
	}

	// Dirty worktree MUST fail closed.
	dirtyRepo := t.TempDir()
	_, _ = gitOut(dirtyRepo, "init", "-q")
	_, _ = gitOut(dirtyRepo, "config", "user.name", "t")
	_, _ = gitOut(dirtyRepo, "config", "user.email", "t@example.com")
	_ = os.WriteFile(filepath.Join(dirtyRepo, "VERSION"), []byte("0.3.0\n"), 0o644)
	_, _ = gitOut(dirtyRepo, "add", "VERSION")
	_, _ = gitOut(dirtyRepo, "commit", "-qm", "init")
	_ = os.WriteFile(filepath.Join(dirtyRepo, "dirty.txt"), []byte("x"), 0o644)
	if _, d, err := DryRunRelease(ReleaseOptions{RepoDir: dirtyRepo}); err == nil || !strings.Contains(err.Error(), "dirty") {
		_ = os.RemoveAll(d)
		t.Fatalf("expected dirty worktree error, got %v", err)
	}
}
