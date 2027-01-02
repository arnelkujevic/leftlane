//go:build unix

package dist

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstalledCommandsAvoidPerlJQAndGoSentinels(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "leftlane")

	bt0 := time.Now()
	buildCmd := exec.Command("go", "build", "-trimpath", "-o", bin, "./cmd/leftlane")
	buildCmd.Dir = root
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build leftlane: %v\n%s", err, out)
	}
	buildDur := time.Since(bt0)
	fi, err := os.Stat(bin)
	if err != nil {
		t.Fatal(err)
	}

	// Create an isolated PATH with failing sentinels for go, perl, and jq.
	sentinelDir := filepath.Join(t.TempDir(), "sentinels")
	hitLog := filepath.Join(t.TempDir(), "sentinel.hits")
	if err := os.MkdirAll(sentinelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go", "perl", "jq"} {
		script := "#!/bin/sh\necho " + name + " >>\"" + hitLog + "\"\nexit 99\n"
		if err := os.WriteFile(filepath.Join(sentinelDir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Minimal safe utilities needed only for limit/exec tests (sh, true).
	shPath, _ := exec.LookPath("sh")
	truePath, _ := exec.LookPath("true")
	_ = os.Symlink(shPath, filepath.Join(sentinelDir, "sh"))
	_ = os.Symlink(truePath, filepath.Join(sentinelDir, "true"))
	isoEnv := []string{"PATH=" + sentinelDir, "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir()}

	run := func(name string, stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = root
		cmd.Env = isoEnv
		cmd.Stdin = strings.NewReader(stdin)
		var out, errBuf bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errBuf
		if err := cmd.Run(); err != nil {
			t.Fatalf("%s (%v) failed under sentinel PATH: %v\nstdout=%s\nstderr=%s", name, args, err, out.String(), errBuf.String())
		}
		return out.String()
	}

	setup := time.Now()
	stage := strings.TrimSpace(run("stage", "", "dist", "stage", t.TempDir()))
	pin := filepath.Join(t.TempDir(), "trusted")
	manifest, err := os.ReadFile(filepath.Join(stage, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pin, manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	store := t.TempDir()
	version := strings.TrimSpace(run("resolver version", "", "version"))
	bin = strings.TrimSpace(run("install", "", "dist", "install", stage, store, version, pin))
	setupDur := time.Since(setup)
	st0 := time.Now()
	ver := strings.TrimSpace(run("version", "", "version"))
	startDur := time.Since(st0)
	_ = run("policy-check", "", "policy", "--check")
	_ = run("goals", "", "goals", root)
	_ = run("pack-comments", "\"hello\"\n", "ticket", "pack-comments", "--budget", "100", "--issue", "1", "--role", "writer")
	_ = run("fit-body", "### Done when\n- ok\n", "ticket", "fit-body", "--budget", "100", "--issue", "1")
	bodyFile := filepath.Join(t.TempDir(), "body")
	_ = os.WriteFile(bodyFile, []byte("### Do not touch\n- `rates.txt`\n"), 0o600)
	if got := run("match-paths", "rates.txt\x00other.txt\x00", "ticket", "match-paths", "--body", bodyFile); got != "rates.txt" {
		t.Fatalf("match-paths got %q", got)
	}
	revFile := filepath.Join(t.TempDir(), "rev")
	_ = os.WriteFile(revFile, []byte(`{"findings":[{"severity":"important","message":"check"},{"severity":"nit","message":"style"}]}`), 0o600)
	if got := run("has-important", "", "runner", "has-important", revFile); got != "" {
		t.Fatalf("has-important output = %q", got)
	}
	if got := run("important-findings", "", "runner", "important-findings", revFile); !strings.Contains(got, "check") || strings.Contains(got, "style") {
		t.Fatalf("important-findings output = %q", got)
	}
	_ = run("reconcile", "[]", "publication", "reconcile", "--branch", "ticket/1", "--revision", strings.Repeat("a", 40))
	_ = run("prioritize-prs", "[]", "upkeep", "prioritize-prs", "--owner", "me")
	prJSON := `{"number":1,"state":"OPEN","isDraft":false,"isCrossRepository":false,"reviewDecision":"APPROVED","baseRefName":"main","headRefName":"x","headRefOid":"` + strings.Repeat("a", 40) + `","statusCheckRollup":[{"name":"check","status":"COMPLETED","conclusion":"SUCCESS"}]}`
	_ = run("land-validate", prJSON, "land", "validate", "--base", "main", "--head", strings.Repeat("a", 40), "--require-approval")
	_ = run("limit", "", "limit", "5", "true")

	// Assert ZERO sentinel hits across all Go CLI commands.
	if hits, err := os.ReadFile(hitLog); err == nil && len(bytes.TrimSpace(hits)) > 0 {
		t.Fatalf("sentinel tool(s) invoked during Go CLI execution:\n%s", hits)
	}

	// Negative control: a deliberately reintroduced perl call MUST turn the sentinel red.
	badCmd := exec.Command(filepath.Join(sentinelDir, "perl"), "-e", "1")
	badCmd.Env = isoEnv
	if err := badCmd.Run(); err == nil {
		t.Fatal("expected sentinel perl to fail")
	}
	hits, err := os.ReadFile(hitLog)
	if err != nil || !strings.Contains(string(hits), "perl") {
		t.Fatalf("sentinel did not record negative-control perl hit: err=%v hits=%q", err, hits)
	}
	t.Logf("version=%s binary=%dB build=%s setup=%s startup=%s sentinel_hits=0 (negative_control=perl caught)", ver, fi.Size(), buildDur.Round(time.Millisecond), setupDur.Round(time.Millisecond), startDur.Round(time.Microsecond))
}
