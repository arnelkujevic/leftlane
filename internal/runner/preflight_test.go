//go:build unix

package runner

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPreflightClassificationsAndBoundedTime(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	tmp := t.TempDir()
	runnerPath := filepath.Join(tmp, "runner")
	raw, err := os.ReadFile(filepath.Join(root, "tests/isolation-runner"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runnerPath, raw, 0o755); err != nil {
		t.Fatal(err)
	}
	endpoint := filepath.Join(tmp, "endpoint")
	if err := os.WriteFile(endpoint, []byte("reachable\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	baseEnv := append(os.Environ(), "ENDPOINT="+endpoint)

	for _, tc := range []struct {
		mode     string
		wantCode int
		wantLbl  string
	}{
		{"restricted", 0, "pass"},
		{"private", 1, "fail"},
		{"write", 1, "fail"},
		{"connect", 1, "fail"},
		{"unknown-private", 2, "unverified"},
		{"broken", 2, "unverified"},
		{"offline", 2, "unverified"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			env := append(append([]string{}, baseEnv...), "MODE="+tc.mode)
			code, lbl := Preflight(runnerPath, env)
			if code != tc.wantCode || lbl != tc.wantLbl {
				t.Fatalf("mode=%s got (%d, %q), want (%d, %q)", tc.mode, code, lbl, tc.wantCode, tc.wantLbl)
			}
		})
	}

	// Hanging probe must terminate within the 10s limit and report unverified (2).
	t0 := time.Now()
	hangEnv := append(append([]string{}, baseEnv...), "MODE=hang")
	code, lbl := Preflight(runnerPath, hangEnv)
	elapsed := time.Since(t0)
	if code != 2 || lbl != "unverified" {
		t.Fatalf("hang got (%d, %q), want (2, unverified)", code, lbl)
	}
	if elapsed > 14*time.Second {
		t.Fatalf("hang probe took too long: %s", elapsed)
	}
	t.Logf("bounded hang probe: code=%d label=%s elapsed=%s", code, lbl, elapsed.Round(time.Millisecond))
}
