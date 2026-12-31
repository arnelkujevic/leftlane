package dist

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type releaseTarget struct {
	OS   string
	Arch string
}

type ReleaseArtifact struct {
	Name      string
	SHA256    string
	SizeBytes int64
}

var releaseTargets = []releaseTarget{
	{OS: "linux", Arch: "amd64"},
	{OS: "linux", Arch: "arm64"},
	{OS: "darwin", Arch: "amd64"},
	{OS: "darwin", Arch: "arm64"},
}

func supportedTarget(goos, arch string) bool {
	for _, target := range releaseTargets {
		if target.OS == goos && target.Arch == arch {
			return true
		}
	}
	return false
}

// BuildRelease builds each supported artifact twice and publishes only matching bytes.
func BuildRelease(opts ReleaseOptions) ([]ReleaseArtifact, error) {
	repoAbs, outputAbs, err := releasePaths(opts)
	if err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(filepath.Dir(outputAbs), ".leftlane-release-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	artifacts, err := buildReleaseAssets(opts, repoAbs, stage)
	if err != nil {
		return nil, err
	}
	version, err := releaseVersion(opts.ExpectedVersion, repoAbs)
	if err != nil {
		return nil, err
	}
	if err := VerifyRelease(stage, version); err != nil {
		return nil, err
	}
	if err := os.Rename(stage, outputAbs); err != nil {
		return nil, err
	}
	return artifacts, nil
}

func releasePaths(opts ReleaseOptions) (string, string, error) {
	if opts.OutputDir == "" {
		return "", "", fmt.Errorf("release output directory is required")
	}
	repo := opts.RepoDir
	if repo == "" {
		repo = "."
	}
	repoAbs, err := filepath.Abs(repo)
	if err != nil {
		return "", "", err
	}
	outputAbs, err := filepath.Abs(opts.OutputDir)
	if err != nil {
		return "", "", err
	}
	outputRel, err := filepath.Rel(repoAbs, outputAbs)
	if err != nil {
		return "", "", err
	}
	if outputRel != ".." && !strings.HasPrefix(outputRel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("release output must be outside the source checkout")
	}
	if _, err := os.Lstat(outputAbs); err == nil {
		return "", "", fmt.Errorf("release output already exists: %s", outputAbs)
	} else if !os.IsNotExist(err) {
		return "", "", err
	}
	if err := os.MkdirAll(filepath.Dir(outputAbs), 0o755); err != nil {
		return "", "", err
	}
	return repoAbs, outputAbs, nil
}

func buildReleaseAssets(opts ReleaseOptions, repo, stage string) ([]ReleaseArtifact, error) {
	artifacts := make([]ReleaseArtifact, 0, len(releaseTargets))
	for _, target := range releaseTargets {
		artifact, err := buildReleaseAsset(opts, repo, stage, target)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, artifact)
	}
	var sums strings.Builder
	for _, artifact := range artifacts {
		fmt.Fprintf(&sums, "%s  %s\n", artifact.SHA256, artifact.Name)
	}
	if err := os.WriteFile(filepath.Join(stage, "SHA256SUMS"), []byte(sums.String()), 0o644); err != nil {
		return nil, err
	}
	bootstrap, err := regular(filepath.Join(repo, "leftlane"), true)
	if err != nil {
		return nil, fmt.Errorf("read bootstrap: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stage, "leftlane"), bootstrap, 0o755); err != nil {
		return nil, err
	}
	return artifacts, nil
}

func buildReleaseAsset(opts ReleaseOptions, repo, stage string, target releaseTarget) (ReleaseArtifact, error) {
	buildOpts := opts
	buildOpts.RepoDir = repo
	buildOpts.GOOS = target.OS
	buildOpts.GOARCH = target.Arch
	first, firstDir, err := DryRunRelease(buildOpts)
	if err != nil {
		return ReleaseArtifact{}, fmt.Errorf("first %s/%s build: %w", target.OS, target.Arch, err)
	}
	defer func() { _ = os.RemoveAll(firstDir) }()
	second, secondDir, err := DryRunRelease(buildOpts)
	if err != nil {
		return ReleaseArtifact{}, fmt.Errorf("second %s/%s build: %w", target.OS, target.Arch, err)
	}
	defer func() { _ = os.RemoveAll(secondDir) }()
	if first.SHA256 != second.SHA256 || first.SizeBytes != second.SizeBytes {
		return ReleaseArtifact{}, fmt.Errorf("non-reproducible %s/%s release build", target.OS, target.Arch)
	}
	if err := VerifyStagedCandidate(firstDir); err != nil {
		return ReleaseArtifact{}, fmt.Errorf("verify %s/%s build: %w", target.OS, target.Arch, err)
	}
	data, err := regular(filepath.Join(firstDir, first.Artifact), true)
	if err == nil {
		err = os.WriteFile(filepath.Join(stage, first.Artifact), data, 0o755)
	}
	if err != nil {
		return ReleaseArtifact{}, fmt.Errorf("stage %s: %w", first.Artifact, err)
	}
	return ReleaseArtifact{Name: first.Artifact, SHA256: first.SHA256, SizeBytes: first.SizeBytes}, nil
}

func releaseVersion(expected, repo string) (string, error) {
	if expected != "" {
		return expected, nil
	}
	versionBytes, err := os.ReadFile(filepath.Join(repo, "VERSION"))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(versionBytes)), nil
}

// VerifyRelease checks the complete four-platform asset set against SHA256SUMS.
func VerifyRelease(dir, version string) error {
	sums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return err
	}
	byName, err := parseSums(version, sums)
	if err != nil {
		return err
	}
	for _, target := range releaseTargets {
		name := fmt.Sprintf("leftlane-%s-%s-%s", version, target.OS, target.Arch)
		data, err := regular(filepath.Join(dir, name), true)
		if err != nil {
			return err
		}
		got := sha256.Sum256(data)
		if hex.EncodeToString(got[:]) != byName[name] {
			return fmt.Errorf("SHA-256 mismatch for %s", name)
		}
	}
	if _, err := regular(filepath.Join(dir, "leftlane"), true); err != nil {
		return fmt.Errorf("missing release bootstrap: %w", err)
	}
	return nil
}
