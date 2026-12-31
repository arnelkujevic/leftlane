package dist

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuildReleaseProducesVerifiedArtifactsAndRejectsMutation(t *testing.T) {
	repo := cloneRepo(t)
	version := readVersion(t, repo)
	output := filepath.Join(t.TempDir(), "release")
	artifacts, err := BuildRelease(ReleaseOptions{RepoDir: repo, OutputDir: output, ExpectedVersion: version})
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 4 {
		t.Fatalf("built %d artifacts, want 4", len(artifacts))
	}
	if err := VerifyRelease(output, version); err != nil {
		t.Fatalf("verify release: %v", err)
	}
	pinPath := filepath.Join(output, "leftlane.pin")
	if err := WritePin(version, filepath.Join(output, "SHA256SUMS"), pinPath); err != nil {
		t.Fatalf("write release pin: %v", err)
	}
	if _, err := os.Stat(pinPath); err != nil {
		t.Fatalf("release pin is missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(output, "leftlane")); err != nil {
		t.Fatalf("bootstrap is not included: %v", err)
	}

	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		name := "leftlane-" + version + "-" + runtime.GOOS + "-" + runtime.GOARCH
		cmd := exec.Command(filepath.Join(output, name), "version")
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != version {
			t.Fatalf("real artifact version: %v, output=%q", err, out)
		}
	}

	for _, artifact := range artifacts {
		if len(artifact.SHA256) != 64 || artifact.SizeBytes == 0 {
			t.Errorf("invalid artifact metadata: %+v", artifact)
		}
	}
	asset := filepath.Join(output, "leftlane-"+version+"-linux-amd64")
	data, err := os.ReadFile(asset)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 0xff
	if err := os.WriteFile(asset, data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := VerifyRelease(output, version); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("changed release asset passed verification: %v", err)
	}
}

func TestGeneratePinRejectsMissingPlatform(t *testing.T) {
	if _, err := GeneratePin("0.5.0-rc.1", []byte(strings.Repeat("0", 64)+"  leftlane-0.5.0-rc.1-linux-amd64\n")); err == nil {
		t.Fatal("incomplete release manifest produced a pin")
	}
}

func TestGeneratePinIncludesEveryPlatform(t *testing.T) {
	var sums strings.Builder
	for i, target := range releaseTargets {
		name := "leftlane-0.5.0-rc.1-" + target.OS + "-" + target.Arch
		fmt.Fprintf(&sums, "%064x  %s\n", i+1, name)
	}
	got, err := GeneratePin("0.5.0-rc.1", []byte(sums.String()))
	if err != nil {
		t.Fatal(err)
	}
	want := "version=0.5.0-rc.1\n"
	for i, target := range releaseTargets {
		want += fmt.Sprintf("%s-%s=%064x\n", target.OS, target.Arch, i+1)
	}
	if string(got) != want {
		t.Fatalf("pin = %q, want %q", got, want)
	}
}

func cloneRepo(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "repo")
	cmd := exec.Command("git", "clone", "--quiet", "--local", "--no-hardlinks", root, dest)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("clone repo: %v\n%s", err, out)
	}
	return dest
}

func readVersion(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}
