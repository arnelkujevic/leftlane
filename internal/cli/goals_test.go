package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoalsCommandOnRepo(t *testing.T) {
	root := filepath.Join("..", "..")
	var out, errBuf bytes.Buffer
	if code := Run([]string{"goals", root}, &out, &errBuf); code != 0 {
		t.Fatalf("goals: exit %d, want 0 (out=%q err=%q)", code, out.String(), errBuf.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("goals: unexpected stderr %q", errBuf.String())
	}
	got := out.String()
	for _, want := range []string{
		"snapshot\tok\t",
		"policy\tok\t",
		"gate\tok\t",
		"stop-push-limit\tok\t",
		"upkeep-context\tok\t",
		"AGENTS.md_bytes\t",
		"live_model_pass_rate\tunknown",
		"live_token_usage\tunknown",
		"real_reviewer_host_sandbox\tunknown",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("goals output missing %q:\n%s", want, got)
		}
	}
}

func TestGoalsFailsClosedOnMissingProofFile(t *testing.T) {
	dir := t.TempDir()
	for _, g := range coreGoals {
		for _, rel := range g.Files {
			if rel == "internal/settings/settings.go" {
				continue
			}
			full := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, rel := range promptFiles {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var out, errBuf bytes.Buffer
	if code := Run([]string{"goals", dir}, &out, &errBuf); code != 1 {
		t.Fatalf("goals missing proof: exit %d, want 1 (out=%q err=%q)", code, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "policy\tmissing:internal/settings/settings.go\t") {
		t.Fatalf("goals did not report missing file:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "AGENTS.md_bytes\t5\n") {
		t.Fatalf("goals did not measure live prompt bytes:\n%s", out.String())
	}
}

func TestGoalsBadArgs(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := Run([]string{"goals", "a", "b"}, &out, &errBuf); code != 2 {
		t.Fatalf("goals extra arg: exit %d, want 2", code)
	}
	if code := Run([]string{"goals", filepath.Join(t.TempDir(), "nope")}, &out, &errBuf); code != 2 {
		t.Fatalf("goals missing dir: exit %d, want 2", code)
	}
}
