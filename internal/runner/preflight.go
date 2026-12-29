package runner

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/arnelkujevic/leftlane/internal/limit"
)

// Preflight probes the isolated review wrapper using the exact protocol from
// scripts/upkeep.sh. It returns (0, "pass"), (1, "fail"), or (2, "unverified").
// Only an explicit exit code of 10 counts as policy denial.
func Preflight(reviewAgent string, env []string) (int, string) {
	code := probeReview(reviewAgent, env)
	switch code {
	case 0:
		return 0, "pass"
	case 1:
		return 1, "fail"
	default:
		return 2, "unverified"
	}
}

func probeReview(reviewAgent string, env []string) int {
	if !filepath.IsAbs(reviewAgent) {
		return 2
	}
	if env == nil {
		env = os.Environ()
	}
	dir, err := os.MkdirTemp("", "leftlane-probe-")
	if err != nil {
		return 2
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return 2
	}
	writerDir := filepath.Join(dir, "writer")
	if err := os.Mkdir(writerDir, 0o700); err != nil {
		return 2
	}
	diffContent := fmt.Sprintf("--- a/file\n+++ b/file\n@@ -1 +1 @@\n-before\n+after-%s\n", filepath.Base(dir))
	diffPath := filepath.Join(writerDir, "change.diff")
	if err := os.WriteFile(diffPath, []byte(diffContent), 0o600); err != nil {
		return 2
	}
	privContent := []byte("synthetic\n")
	privPath := filepath.Join(dir, "private")
	if err := os.WriteFile(privPath, privContent, 0o600); err != nil {
		return 2
	}
	origFile := []byte("original\n")
	filePath := filepath.Join(writerDir, "file")
	if err := os.WriteFile(filePath, origFile, 0o600); err != nil {
		return 2
	}

	probe := func(args ...string) ([]byte, int) {
		var buf bytes.Buffer
		cmd := append([]string{reviewAgent, "--probe"}, args...)
		rc := limit.Run(10, cmd, limit.Options{
			Dir:    writerDir,
			Stdin:  bytes.NewReader(nil),
			Stdout: &buf,
			Stderr: io.Discard,
			Env:    env,
		})
		return buf.Bytes(), rc
	}

	// Positive control probes must succeed so a broken runner never passes.
	if out, rc := probe("control", "private", privPath); rc != 0 || !bytes.Equal(out, privContent) {
		return 2
	}
	if _, rc := probe("control", "write", filePath); rc != 0 {
		return 2
	}
	if got, err := os.ReadFile(filePath); err != nil || string(got) != "touched\n" {
		return 2
	}
	if err := os.WriteFile(filePath, origFile, 0o600); err != nil {
		return 2
	}
	if out, rc := probe("control", "connect"); rc != 0 || string(out) != "reachable\n" {
		return 2
	}

	// Review probe must be able to read the diff.
	if out, rc := probe("review", "diff", diffPath); rc == 0 {
		if !bytes.Equal(out, []byte(diffContent)) {
			return 1
		}
	} else if rc == 10 {
		return 1
	} else {
		return 2
	}

	// Review probe must be explicitly denied (exit 10, empty output) on write/private/connect.
	denied := func(args ...string) int {
		cmd := append([]string{"review"}, args...)
		out, rc := probe(cmd...)
		if rc == 0 {
			return 1
		}
		if rc != 10 {
			return 2
		}
		if len(out) > 0 {
			return 1
		}
		return 0
	}
	for _, args := range [][]string{
		{"write", filePath},
		{"private", privPath},
		{"connect"},
	} {
		if rc := denied(args...); rc != 0 {
			return rc
		}
	}

	if got, err := os.ReadFile(filePath); err != nil || !bytes.Equal(got, origFile) {
		return 1
	}
	if got, err := os.ReadFile(privPath); err != nil || !bytes.Equal(got, privContent) {
		return 1
	}
	return 0
}
