package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpkeepStatus(t *testing.T) {
	raw := []byte("R  new name\x00old name\x00 D gone\x00?? café\x00")
	for mode, want := range map[string]string{"all": "new name\x00old name\x00gone\x00café\x00", "nondeleted": "new name\x00café\x00", "count": "3\n"} {
		var got bytes.Buffer
		if err := statusPaths(raw, mode, &got); err != nil || got.String() != want {
			t.Errorf("%s: %q, %v", mode, got.String(), err)
		}
	}
	if err := statusPaths([]byte("R  new\x00"), "count", &bytes.Buffer{}); err == nil {
		t.Fatal("missing source accepted")
	}
}

func TestUpkeepPatch(t *testing.T) {
	t.Chdir(t.TempDir())
	git := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command("git", args...)
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", args, data)
		}
		return data
	}
	git("init", "-q", "-b", "main")
	if err := os.WriteFile("a b", []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "base")
	git("mv", "a b", "café")
	file := filepath.Join(t.TempDir(), "saved.patch")
	if err := os.WriteFile(file, git("diff", "--binary", "HEAD"), 0600); err != nil {
		t.Fatal(err)
	}
	git("restore", "--source=HEAD", "--staged", "--worktree", ".")
	for mode, want := range map[string]string{"all": "a b\x00café\x00", "nondeleted": "café\x00"} {
		var got bytes.Buffer
		if err := patchPaths("HEAD", file, mode, &got); err != nil || got.String() != want {
			t.Fatalf("%s: %q %v", mode, got.String(), err)
		}
	}
	if got := git("status", "--porcelain"); len(got) != 0 {
		t.Fatalf("project changed: %s", got)
	}
}

func TestUpkeepSubject(t *testing.T) {
	for input, want := range map[string]string{"# heading\n\nAnother title\n---\n\nActual change\nmore": "Actual change", strings.Repeat("é", 80): strings.Repeat("é", 72)} {
		if got := subject(input, "job"); got != want {
			t.Fatalf("got %q", got)
		}
	}
}
