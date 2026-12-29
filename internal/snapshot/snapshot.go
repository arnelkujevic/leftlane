package snapshot

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// inventoryEntry lists either a literal relative path or a single-level glob
// evaluated inside the kit directory, in the exact order used by snapshot.sh.
var inventoryEntries = []string{
	"scripts/limit",
	"scripts/stop.sh",
	"scripts/agent",
	"scripts/land.sh",
	"scripts/upkeep.sh",
	".githooks/*",
	".agents/*.md",
	".github/PULL_REQUEST_TEMPLATE.md",
	".github/ISSUE_TEMPLATE/task.yml",
	".github/ISSUE_TEMPLATE/bug.yml",
	".github/ISSUE_TEMPLATE/epic.yml",
	".claude/settings.json",
	".codex/config.toml",
	".codex/hooks.json",
	".codex/rules/*",
	".gemini/settings.json",
	"opencode.json",
}

// Options configures a snapshot invocation.
type Options struct {
	KitDir     string
	ProjectDir string
	Print      bool
}

// UsageError indicates invalid arguments (caller should exit 2).
type UsageError struct {
	Msg string
}

func (e *UsageError) Error() string { return e.Msg }

// Build computes the installation manifest bytes for projectDir using kitDir
// as the authoritative source of kit files and VERSION.
func Build(kitDir, projectDir string) ([]byte, error) {
	if kitDir == "" || projectDir == "" {
		return nil, &UsageError{Msg: "both kit and project directories are required"}
	}
	kitAbs, err := filepath.Abs(kitDir)
	if err != nil {
		return nil, err
	}
	projAbs, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, err
	}
	agentsInfo, err := os.Stat(filepath.Join(projAbs, ".agents"))
	if err != nil || !agentsInfo.IsDir() {
		return nil, &UsageError{Msg: fmt.Sprintf("no .agents in %s, copy the files first", projAbs)}
	}

	versionBytes, err := os.ReadFile(filepath.Join(kitAbs, "VERSION"))
	if err != nil {
		return nil, fmt.Errorf("read VERSION: %w", err)
	}
	version := strings.TrimRight(string(versionBytes), "\r\n")
	if version == "" {
		return nil, errors.New("VERSION is empty")
	}

	files, err := collectFiles(kitAbs, projAbs)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "Leftlane %s\n", version)
	if len(files) == 0 {
		return buf.Bytes(), nil
	}

	hashes, err := hashObjects(kitAbs, files)
	if err != nil {
		return nil, err
	}
	for i, rel := range files {
		fmt.Fprintf(&buf, "%s %s\n", hashes[i], rel)
	}
	return buf.Bytes(), nil
}

// Write computes the manifest and atomically writes <project>/.agents/installed.
// If any step fails, any previous installed file is preserved untouched and no
// temporary file is left behind.
func Write(kitDir, projectDir string) error {
	manifest, err := Build(kitDir, projectDir)
	if err != nil {
		return err
	}
	projAbs, err := filepath.Abs(projectDir)
	if err != nil {
		return err
	}
	agentsDir := filepath.Join(projAbs, ".agents")
	listPath := filepath.Join(agentsDir, "installed")
	if info, err := os.Stat(listPath); err == nil && info.IsDir() {
		return fmt.Errorf("%s is a directory", listPath)
	}

	tmp, err := os.CreateTemp(agentsDir, "installed.*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(manifest); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, listPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func collectFiles(kitAbs, projAbs string) ([]string, error) {
	var files []string
	for _, entry := range inventoryEntries {
		if strings.ContainsRune(entry, '*') {
			matches, err := filepath.Glob(filepath.Join(kitAbs, filepath.FromSlash(entry)))
			if err != nil {
				return nil, err
			}
			rels := make([]string, 0, len(matches))
			for _, m := range matches {
				rel, err := filepath.Rel(kitAbs, m)
				if err != nil {
					return nil, err
				}
				rels = append(rels, filepath.ToSlash(rel))
			}
			sort.Strings(rels)
			for _, rel := range rels {
				if isRegularFollowingLinks(filepath.Join(projAbs, filepath.FromSlash(rel))) {
					files = append(files, rel)
				}
			}
			continue
		}
		if isRegularFollowingLinks(filepath.Join(projAbs, filepath.FromSlash(entry))) {
			files = append(files, entry)
		}
	}
	return files, nil
}

func isRegularFollowingLinks(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func hashObjects(kitAbs string, files []string) ([]string, error) {
	args := make([]string, 0, len(files)+3)
	args = append(args, "hash-object", "--no-filters", "--")
	args = append(args, files...)

	cmd := exec.Command("git", args...)
	cmd.Dir = kitAbs
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("git hash-object: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("git hash-object: %w", err)
	}

	raw := strings.TrimRight(stdout.String(), "\n")
	if raw == "" {
		return nil, errors.New("git hash-object returned no hashes")
	}
	lines := strings.Split(raw, "\n")
	if len(lines) != len(files) {
		return nil, fmt.Errorf("git hash-object returned %d hashes for %d files", len(lines), len(files))
	}
	for i, h := range lines {
		h = strings.TrimSuffix(h, "\r")
		if !isValidHash(h) {
			return nil, fmt.Errorf("git hash-object returned invalid hash %q for %s", h, files[i])
		}
		lines[i] = h
	}
	return lines, nil
}

func isValidHash(h string) bool {
	if len(h) != 40 && len(h) != 64 {
		return false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
