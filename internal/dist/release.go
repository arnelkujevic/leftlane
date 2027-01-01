package dist

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ReleaseOptions configures a local, non-publishing release dry run.
type ReleaseOptions struct {
	RepoDir          string
	OutputDir        string
	ExpectedVersion  string // optional: must match VERSION file
	ExpectedRevision string // optional: must match HEAD SHA
	GOOS             string
	GOARCH           string
}

// ReleaseManifest records reproducible build provenance for a staged candidate.
type ReleaseManifest struct {
	Version    string `json:"version"`
	Revision   string `json:"revision"`
	TargetOS   string `json:"target_os"`
	TargetArch string `json:"target_arch"`
	Artifact   string `json:"artifact"`
	SizeBytes  int64  `json:"size_bytes"`
	SHA256     string `json:"sha256"`
	GoVersion  string `json:"go_version"`
	DryRun     bool   `json:"dry_run"`
	BuildMs    int64  `json:"build_ms"`
}

// DryRunRelease validates clean sources, VERSION, and commit provenance, builds
// a reproducible binary into a temporary directory, stages SHA256SUMS and
// release-manifest.json, and returns the manifest and temp directory path.
// It never creates tags, releases, uploads, or persistent files in RepoDir.
// Callers are responsible for removing the returned stageDir.
func DryRunRelease(opts ReleaseOptions) (ReleaseManifest, string, error) {
	repo := opts.RepoDir
	if repo == "" {
		repo = "."
	}
	repoAbs, err := filepath.Abs(repo)
	if err != nil {
		return ReleaseManifest{}, "", err
	}

	// Refuse dirty worktrees (uncommitted or untracked files).
	statusOut, err := gitOut(repoAbs, "status", "--porcelain")
	if err != nil {
		return ReleaseManifest{}, "", fmt.Errorf("cannot inspect git status: %w", err)
	}
	if strings.TrimSpace(statusOut) != "" {
		return ReleaseManifest{}, "", fmt.Errorf("refusing release candidate from dirty worktree")
	}

	rev, err := gitOut(repoAbs, "rev-parse", "HEAD")
	if err != nil {
		return ReleaseManifest{}, "", fmt.Errorf("cannot read HEAD revision: %w", err)
	}
	rev = strings.TrimSpace(rev)
	if opts.ExpectedRevision != "" && rev != opts.ExpectedRevision {
		return ReleaseManifest{}, "", fmt.Errorf("revision mismatch: HEAD is %s, expected %s", rev, opts.ExpectedRevision)
	}

	verBytes, err := os.ReadFile(filepath.Join(repoAbs, "VERSION"))
	if err != nil {
		return ReleaseManifest{}, "", fmt.Errorf("cannot read VERSION: %w", err)
	}
	version := strings.TrimSpace(string(verBytes))
	if !validVersion.MatchString(version) {
		return ReleaseManifest{}, "", fmt.Errorf("invalid VERSION %q", version)
	}
	if opts.ExpectedVersion != "" && version != opts.ExpectedVersion {
		return ReleaseManifest{}, "", fmt.Errorf("version mismatch: VERSION is %s, expected %s", version, opts.ExpectedVersion)
	}

	targetOS := opts.GOOS
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	targetArch := opts.GOARCH
	if targetArch == "" {
		targetArch = runtime.GOARCH
	}
	artName := fmt.Sprintf("leftlane-%s-%s-%s", version, targetOS, targetArch)

	stageDir, err := os.MkdirTemp("", "leftlane-release-dryrun-")
	if err != nil {
		return ReleaseManifest{}, "", err
	}
	binPath := filepath.Join(stageDir, artName)

	t0 := time.Now()
	buildCmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-o", binPath, "./cmd/leftlane")
	buildCmd.Dir = repoAbs
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOPROXY=off", "GOOS="+targetOS, "GOARCH="+targetArch)
	if out, err := buildCmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(stageDir)
		return ReleaseManifest{}, "", fmt.Errorf("build failed: %w\n%s", err, out)
	}
	buildDur := time.Since(t0)

	data, err := regular(binPath, true)
	if err != nil {
		_ = os.RemoveAll(stageDir)
		return ReleaseManifest{}, "", err
	}
	sum := sha256.Sum256(data)
	sumHex := hex.EncodeToString(sum[:])

	sumsPath := filepath.Join(stageDir, "SHA256SUMS")
	if err := os.WriteFile(sumsPath, manifest(artName, data), 0o644); err != nil {
		_ = os.RemoveAll(stageDir)
		return ReleaseManifest{}, "", err
	}

	m := ReleaseManifest{
		Version:    version,
		Revision:   rev,
		TargetOS:   targetOS,
		TargetArch: targetArch,
		Artifact:   artName,
		SizeBytes:  int64(len(data)),
		SHA256:     sumHex,
		GoVersion:  runtime.Version(),
		DryRun:     true,
		BuildMs:    buildDur.Milliseconds(),
	}
	mb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		_ = os.RemoveAll(stageDir)
		return ReleaseManifest{}, "", err
	}
	if err := os.WriteFile(filepath.Join(stageDir, "release-manifest.json"), append(mb, '\n'), 0o644); err != nil {
		_ = os.RemoveAll(stageDir)
		return ReleaseManifest{}, "", err
	}
	return m, stageDir, nil
}

// VerifyStagedCandidate re-checks a staged candidate directory against its
// SHA256SUMS and rejects any tampered or missing bytes.
func VerifyStagedCandidate(stageDir string) error {
	raw, err := regular(filepath.Join(stageDir, "release-manifest.json"), false)
	if err != nil {
		return err
	}
	var m ReleaseManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("invalid release manifest: %w", err)
	}
	if !validVersion.MatchString(m.Version) || !supportedTarget(m.TargetOS, m.TargetArch) {
		return fmt.Errorf("invalid release target %s/%s", m.TargetOS, m.TargetArch)
	}
	name := fmt.Sprintf("leftlane-%s-%s-%s", m.Version, m.TargetOS, m.TargetArch)
	data, err := regular(filepath.Join(stageDir, name), true)
	if err != nil {
		return err
	}
	sums, err := regular(filepath.Join(stageDir, "SHA256SUMS"), false)
	if err != nil {
		return err
	}
	if !bytes.Equal(sums, manifest(name, data)) {
		return fmt.Errorf("SHA-256 mismatch for %s", name)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != m.SHA256 {
		return fmt.Errorf("manifest SHA-256 mismatch: got %s, want %s", got, m.SHA256)
	}
	return nil
}

func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(out.String()))
	}
	return out.String(), nil
}
