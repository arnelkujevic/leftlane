package snapshot

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func copyKit(t *testing.T, root string) string {
	t.Helper()
	kit := filepath.Join(t.TempDir(), "kit")
	copyKitFiles(t, root, kit)
	return kit
}

func copyKitFiles(t *testing.T, source, destination string) {
	t.Helper()
	files, err := Inventory(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range append([]string{"VERSION"}, files...) {
		from := filepath.Join(source, rel)
		info, err := os.Stat(from)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(destination, rel)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, data, info.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBuildAndWriteSnapshotsKitFiles(t *testing.T) {
	root := repoRoot(t)
	kit := copyKit(t, root)
	unrelated := t.TempDir()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(unrelated); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
	assertEmptyManifest(t, kit)
	assertPartialManifest(t, kit)
	assertFullManifest(t, kit)
}

func assertEmptyManifest(t *testing.T, kit string) {
	t.Helper()
	emptyProj := filepath.Join(t.TempDir(), "empty project")
	if err := os.MkdirAll(filepath.Join(emptyProj, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	gotEmpty, err := Build(kit, emptyProj)
	if err != nil {
		t.Fatalf("empty Build: %v", err)
	}
	version, err := os.ReadFile(filepath.Join(kit, "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte("Leftlane " + strings.TrimRight(string(version), "\r\n") + "\n"); !bytes.Equal(gotEmpty, want) {
		t.Fatalf("empty manifest = %q, want %q", gotEmpty, want)
	}
}

func assertPartialManifest(t *testing.T, kit string) {
	t.Helper()
	partial := filepath.Join(t.TempDir(), "partial")
	if err := os.MkdirAll(filepath.Join(partial, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(partial, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(partial, "scripts", "agent"), []byte("local edit\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(partial, ".agents", "ticket.md"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotPartial, err := Build(kit, partial)
	if err != nil {
		t.Fatalf("partial Build: %v", err)
	}
	agentHash, err := hashObjects(kit, []string{"scripts/agent"})
	if err != nil {
		t.Fatal(err)
	}
	if want := agentHash[0] + " scripts/agent\n"; !strings.Contains(string(gotPartial), want) {
		t.Fatalf("partial manifest did not record the kit agent hash %q:\n%s", want, gotPartial)
	}
	if strings.Contains(string(gotPartial), "scripts/check.sh") || strings.Contains(string(gotPartial), "scripts/try.sh") {
		t.Fatalf("project check commands appeared in kit manifest:\n%s", gotPartial)
	}
}

func assertFullManifest(t *testing.T, kit string) {
	t.Helper()
	full := filepath.Join(t.TempDir(), "full")
	if err := os.MkdirAll(full, 0o755); err != nil {
		t.Fatal(err)
	}
	copyKitFiles(t, kit, full)
	if err := os.WriteFile(filepath.Join(full, "scripts", "agent"), []byte("# mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantFull, err := Build(kit, full)
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(kit, full); err != nil {
		t.Fatalf("full Write: %v", err)
	}
	gotFull, err := os.ReadFile(filepath.Join(full, ".agents", "installed"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotFull, wantFull) {
		t.Fatalf("full manifest mismatch:\ngot:\n%s\nwant:\n%s", gotFull, wantFull)
	}
}

func TestFaultInjectionAndBatchCount(t *testing.T) {
	root := repoRoot(t)
	kit := copyKit(t, root)
	proj := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(filepath.Join(proj, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}

	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	callsFile := filepath.Join(t.TempDir(), "calls")
	wrapper := "#!/bin/sh\n" +
		"if [ \"$1\" = hash-object ]; then\n" +
		"  echo run >>\"$CALLS\"\n" +
		"  case $FAULT in\n" +
		"    fail) exit 1 ;;\n" +
		"    short) exit 0 ;;\n" +
		"    invalid) echo broken; exit 0 ;;\n" +
		"    extra) \"$REAL_GIT\" \"$@\" && echo extra; exit ;;\n" +
		"  esac\n" +
		"fi\n" +
		"exec \"$REAL_GIT\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "git"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("REAL_GIT", realGit)
	t.Setenv("CALLS", callsFile)

	// Empty install invokes git 0 times
	t.Setenv("FAULT", "ok")
	if err := os.WriteFile(callsFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(kit, proj); err != nil {
		t.Fatalf("empty Write: %v", err)
	}
	if b, _ := os.ReadFile(callsFile); len(b) != 0 {
		t.Fatalf("empty install invoked git: %q", string(b))
	}

	// Copy full kit and verify 1 batch git hash-object call
	copyKitFiles(t, kit, proj)
	if err := os.WriteFile(callsFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(kit, proj); err != nil {
		t.Fatalf("full Write: %v", err)
	}
	b, _ := os.ReadFile(callsFile)
	if lines := strings.Count(string(b), "\n"); lines != 1 {
		t.Fatalf("expected 1 git hash-object batch, got %d (%q)", lines, string(b))
	}
	listPath := filepath.Join(proj, ".agents", "installed")
	saved, err := os.ReadFile(listPath)
	if err != nil {
		t.Fatal(err)
	}

	// Injected faults must fail without damaging prior installed file or leaving temp files
	for _, fault := range []string{"fail", "short", "invalid", "extra"} {
		t.Setenv("FAULT", fault)
		if err := Write(kit, proj); err == nil {
			t.Fatalf("fault %s unexpectedly succeeded", fault)
		}
		after, err := os.ReadFile(listPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(after, saved) {
			t.Fatalf("fault %s modified installed file", fault)
		}
		entries, err := os.ReadDir(filepath.Join(proj, ".agents"))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "installed.") {
				t.Fatalf("fault %s left temp file %s", fault, e.Name())
			}
		}
	}

	// Missing kit file during hashing fails and leaves installed untouched
	t.Setenv("FAULT", "ok")
	if err := os.Remove(filepath.Join(kit, "scripts", "agent")); err != nil {
		t.Fatal(err)
	}
	if err := Write(kit, proj); err == nil {
		t.Fatal("missing kit file unexpectedly succeeded")
	}
	after, err := os.ReadFile(listPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, saved) {
		t.Fatal("missing kit file modified installed file")
	}
}

func TestMissingAgentsAndBadArgs(t *testing.T) {
	if _, err := Build("", "."); err == nil {
		t.Fatal("expected error for empty kit dir")
	}
	if _, err := Build(".", ""); err == nil {
		t.Fatal("expected error for empty project dir")
	}
	kit := copyKit(t, repoRoot(t))
	noAgents := t.TempDir()
	if _, err := Build(kit, noAgents); err == nil {
		t.Fatal("expected error for project without .agents")
	}
}
