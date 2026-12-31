package hooks

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/settings"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func setupProject(t *testing.T) (repo, remote string) {
	t.Helper()
	base := t.TempDir()
	remote = filepath.Join(base, "remote.git")
	repo = filepath.Join(base, "p")
	runGit(t, base, "init", "-q", "--bare", "-b", "main", remote)
	runGit(t, base, "clone", "-q", remote, repo)
	runGit(t, repo, "checkout", "-q", "-B", "main")
	if err := os.MkdirAll(filepath.Join(repo, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	checkScript := "#!/bin/sh\n[ ! -f red ] || { echo 'FAIL: red marker'; exit 1; }\n[ ! -f hang ] || { sleep 10; }\necho ok\n"
	if err := os.WriteFile(filepath.Join(repo, "scripts", "check.sh"), []byte(checkScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "scripts", "try.sh"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "app.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	settingsData, err := os.ReadFile(filepath.Join("..", "..", settings.FileName))
	if err != nil {
		t.Fatal(err)
	}
	var configFile map[string]any
	if err := json.Unmarshal(settingsData, &configFile); err != nil {
		t.Fatal(err)
	}
	configFile["check"] = []string{"sh", "scripts/check.sh"}
	configFile["try"] = []string{"sh", "scripts/try.sh"}
	settingsData, err = json.MarshalIndent(configFile, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, settings.FileName), settingsData, 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-qm", "base")
	runGit(t, repo, "push", "-q", "origin", "main")
	runGit(t, repo, "remote", "set-head", "origin", "-a")
	return repo, remote
}

func invokeStop(t *testing.T, repo, session string, extraEnv ...string) map[string]string {
	t.Helper()
	config, err := settings.LoadCommitted(repo)
	if err != nil {
		t.Fatal(err)
	}
	return invokeStopWithSettings(t, repo, session, config, extraEnv...)
}

func invokeStopWithSettings(t *testing.T, repo, session string, config settings.Config, extraEnv ...string) map[string]string {
	t.Helper()
	var out, errBuf bytes.Buffer
	env := append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
	env = append(env, extraEnv...)
	in := `{"session_id":"` + session + `"}`
	if code := RunStop(StopOptions{Dir: repo, Settings: config, Stdin: strings.NewReader(in), Stdout: &out, Stderr: &errBuf, Env: env}); code != 0 {
		t.Fatalf("RunStop exit %d (stderr=%q)", code, errBuf.String())
	}
	if out.Len() == 0 {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatalf("invalid JSON %q: %v", out.String(), err)
	}
	return m
}

func TestStopBeforeFirstCommit(t *testing.T) {
	repo, _ := setupProject(t)
	runGit(t, repo, "checkout", "--orphan", "new")
	config, err := settings.Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "red"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "red")
	if got := invokeStopWithSettings(t, repo, "first", config); got["decision"] != "block" || !strings.Contains(got["reason"], "red marker") {
		t.Fatalf("expected check feedback before first commit, got %v", got)
	}
}

func TestStopCleanCachedDirtyRenameSymlinkBreakerTimeout(t *testing.T) {
	repo, _ := setupProject(t)

	// Clean on main -> silent exit 0
	if got := invokeStop(t, repo, "s1"); got != nil {
		t.Fatalf("clean main expected no output, got %v", got)
	}

	// Dirty green -> cached; unchanged second call skips check
	if err := os.WriteFile(filepath.Join(repo, "new.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := invokeStop(t, repo, "s1"); got != nil {
		t.Fatalf("dirty green expected no output, got %v", got)
	}
	greenPath := filepath.Join(repo, ".git", "agent-check", "green")
	fp1, err := os.ReadFile(greenPath)
	if err != nil {
		t.Fatal(err)
	}

	// Renamed/mode/symlink change invalidates fingerprint
	if err := os.Rename(filepath.Join(repo, "new.txt"), filepath.Join(repo, "renamed.txt")); err != nil {
		t.Fatal(err)
	}
	fp2, err := TreeFingerprint(repo)
	if err != nil || fp2 == strings.TrimSpace(string(fp1)) {
		t.Fatalf("rename did not change fingerprint: %v (%s vs %s)", err, fp1, fp2)
	}
	if err := os.Symlink("renamed.txt", filepath.Join(repo, "lnk")); err != nil {
		t.Fatal(err)
	}
	fp3, err := TreeFingerprint(repo)
	if err != nil || fp3 == fp2 {
		t.Fatalf("symlink did not change fingerprint")
	}

	// Red 3-strike breaker + concurrent session isolation
	if err := os.WriteFile(filepath.Join(repo, "red"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	r1 := invokeStop(t, repo, "sessA")
	if r1["decision"] != "block" || !strings.Contains(r1["reason"], "FAIL: red marker") {
		t.Fatalf("strike 1 unexpected: %v", r1)
	}
	rOther := invokeStop(t, repo, "sessB")
	if rOther["decision"] != "block" || strings.Contains(rOther["reason"], "Two fixes failed") {
		t.Fatalf("separate session leaked strike count: %v", rOther)
	}
	_ = invokeStop(t, repo, "sessA") // strike 2
	r3 := invokeStop(t, repo, "sessA")
	if r3["decision"] != "block" || !strings.Contains(r3["reason"], "Two fixes failed") {
		t.Fatalf("strike 3 missing assumption hint: %v", r3)
	}
	r4 := invokeStop(t, repo, "sessA")
	if r4["decision"] != "" || !strings.Contains(r4["systemMessage"], "still red after three tries") {
		t.Fatalf("strike 4 did not release control: %v", r4)
	}

	// Timeout returns 124 wording and does not cache green
	_ = os.Remove(filepath.Join(repo, "red"))
	if err := os.WriteFile(filepath.Join(repo, "hang"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	greenBefore, _ := os.ReadFile(greenPath)
	config, err := settings.LoadCommitted(repo)
	if err != nil {
		t.Fatal(err)
	}
	config.Seconds.Stop = 1
	rt := invokeStopWithSettings(t, repo, "timeoutS", config)
	if rt["decision"] != "block" || !strings.Contains(rt["reason"], "did not finish in 1 seconds") {
		t.Fatalf("timeout unexpected: %v", rt)
	}
	greenAfter, _ := os.ReadFile(greenPath)
	if !bytes.Equal(greenBefore, greenAfter) {
		t.Fatalf("timeout modified green cache")
	}

	// Gate-file warning on green
	_ = os.Remove(filepath.Join(repo, "hang"))
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rg := invokeStop(t, repo, "gateS")
	if !strings.Contains(rg["systemMessage"], "AGENTS.md") {
		t.Fatalf("missing gate-file notice: %v", rg)
	}
}

func TestStopExcerptBoundsUTF8AndFirstFailure(t *testing.T) {
	var b strings.Builder
	b.WriteString(strings.Repeat("setup line ok\n", 120))
	b.WriteString("FAIL: buried root cause äöü\n")
	b.WriteString(strings.Repeat("teardown line\n", 700))
	b.WriteString("FINAL DIAGNOSTIC LINE\n")
	ex := Excerpt([]byte(b.String()))
	if len(ex) > maxExcerptBytes {
		t.Fatalf("excerpt too large: %d", len(ex))
	}
	for _, want := range []string{"FAIL: buried root cause äöü", "... [omitted ", "FINAL DIAGNOSTIC LINE"} {
		if !strings.Contains(ex, want) {
			t.Fatalf("excerpt missing %q:\n%s", want, ex)
		}
	}
}

func TestPrePushBlocksDefaultBranchIntermediateSecretAndMissingGit(t *testing.T) {
	repo, remote := setupProject(t)
	config, err := settings.LoadCommitted(repo)
	if err != nil {
		t.Fatal(err)
	}
	zero := strings.Repeat("0", 40)

	// Direct push to main blocked (non-zero oldSHA)
	head := runGit(t, repo, "rev-parse", "HEAD")
	var errBuf bytes.Buffer
	line := "refs/heads/main " + head + " refs/heads/main " + head + "\n"
	if code := RunPrePush(PrePushOptions{Dir: repo, Remote: "origin", Settings: config, Stdin: strings.NewReader(line), Stderr: &errBuf}); code != 1 || !strings.Contains(errBuf.String(), "blocked") {
		t.Fatalf("direct main push: code=%d stderr=%q", code, errBuf.String())
	}

	// Branch deletion allowed
	errBuf.Reset()
	del := "(delete) " + zero + " refs/heads/old " + head + "\n"
	if code := RunPrePush(PrePushOptions{Dir: repo, Remote: "origin", Settings: config, Stdin: strings.NewReader(del), Stderr: &errBuf}); code != 0 {
		t.Fatalf("branch delete failed: code=%d stderr=%q", code, errBuf.String())
	}

	// Synthetic forbidden marker in intermediate commit (added then removed)
	runGit(t, repo, "checkout", "-q", "-b", "topic")
	fakeTok := "ghp_" + strings.Repeat("a", 36)
	if err := os.WriteFile(filepath.Join(repo, "leak.txt"), []byte(fakeTok+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "leak.txt")
	runGit(t, repo, "commit", "-qm", "add synthetic")
	leakSHA := runGit(t, repo, "rev-parse", "HEAD")
	runGit(t, repo, "rm", "-q", "leak.txt")
	runGit(t, repo, "commit", "-qm", "remove synthetic")
	topicSHA := runGit(t, repo, "rev-parse", "HEAD")

	errBuf.Reset()
	topicLine := "refs/heads/topic " + topicSHA + " refs/heads/topic " + zero + "\n"
	if code := RunPrePush(PrePushOptions{Dir: repo, Remote: "origin", Settings: config, Stdin: strings.NewReader(topicLine), Stderr: &errBuf}); code != 1 || !strings.Contains(errBuf.String(), leakSHA) {
		t.Fatalf("intermediate secret missed: code=%d leak=%s stderr=%q", code, leakSHA, errBuf.String())
	}

	// Private-key NUL near miss is allowed (matching Perl (?!\0) boundary)
	km := loadKeyMatcher(config)
	pemMarker := "-----BEGIN " + "PRIVATE KEY-----"
	if km.matchesLine([]byte(pemMarker + "\x00")) {
		t.Fatalf("expected NUL-terminated PEM header near miss to be ignored")
	}
	if !km.matchesLine([]byte(pemMarker + "\n")) {
		t.Fatalf("expected real PEM header to match")
	}

	// Missing git fails closed (exit 1)
	_ = remote
	t.Setenv("PATH", t.TempDir())
	errBuf.Reset()
	if code := RunPrePush(PrePushOptions{Dir: repo, Remote: "origin", Settings: config, Stdin: strings.NewReader(topicLine), Stderr: &errBuf}); code != 1 {
		t.Fatalf("missing git must fail closed, got %d", code)
	}
}
