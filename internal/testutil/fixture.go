// Package testutil provides standard-library Go fixture helpers replacing
// ad-hoc Perl and jq utilities in CI tests while keeping shell entry points.
package testutil

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// InitGitRepo creates a disposable git repository with deterministic identity
// and no global git config interference.
func InitGitRepo(dir, branch string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if branch == "" {
		branch = "main"
	}
	cmds := [][]string{
		{"init", "-q", "-b", branch},
		{"config", "user.name", "test"},
		{"config", "user.email", "test@example.com"},
		{"config", "commit.gpgsign", "false"},
	}
	for _, args := range cmds {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %v: %w\n%s", args, err, out)
		}
	}
	return nil
}

// WriteExecutable writes an executable script file under dir.
func WriteExecutable(dir, name, content string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
		return "", err
	}
	return p, nil
}

// ReadJSONStringField decodes a top-level string field without shelling out to jq.
func ReadJSONStringField(data []byte, field string) (string, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return "", fmt.Errorf("invalid JSON: %w", err)
	}
	raw, ok := obj[field]
	if !ok {
		return "", fmt.Errorf("missing field %q", field)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("field %q is not a string: %w", field, err)
	}
	return s, nil
}

// ExtractMarkdownSection returns the content of a markdown heading section
// (without shelling out to perl/awk).
func ExtractMarkdownSection(md []byte, heading string) (string, error) {
	re := regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*$`)
	lines := strings.Split(string(md), "\n")
	in := false
	lvl := 0
	var buf strings.Builder
	for _, line := range lines {
		if m := re.FindStringSubmatch(line); m != nil {
			curLvl := len(m[1])
			title := m[2]
			if in && curLvl <= lvl {
				return buf.String(), nil
			}
			if !in && title == heading {
				in = true
				lvl = curLvl
				buf.WriteString(line)
				buf.WriteByte('\n')
				continue
			}
		}
		if in {
			buf.WriteString(line)
			buf.WriteByte('\n')
		}
	}
	if !in {
		return "", fmt.Errorf("heading %q not found", heading)
	}
	return buf.String(), nil
}

// CountLines counts newline-delimited lines matching `wc -l`.
func CountLines(data []byte) int {
	return bytes.Count(data, []byte("\n"))
}

// FindLegacyInterpreterCalls scans a Go source file for direct exec calls to
// perl or jq (helps CI keep Go code free of legacy interpreter dependencies).
func FindLegacyInterpreterCalls(src []byte) []int {
	re := regexp.MustCompile(`exec\.Command\("?(?:perl|jq)"?[,)]`)
	var lines []int
	for i, line := range strings.Split(string(src), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if re.MatchString(line) {
			lines = append(lines, i+1)
		}
	}
	return lines
}
