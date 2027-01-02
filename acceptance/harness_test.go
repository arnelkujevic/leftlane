package acceptance

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
	"github.com/arnelkujevic/leftlane/internal/testutil"
)

type entryPoint struct {
	root   string
	binary string
}

type fixture struct {
	root    string
	project string
	remote  string
	hub     string
	binDir  string
}

func TestMain(m *testing.M) {
	if hasTestSelector(os.Args) {
		os.Exit(m.Run())
	}
	os.Exit(runAcceptanceSuite())
}

func hasTestSelector(args []string) bool {
	for _, arg := range args {
		if arg == "-test.run" || arg == "-test.list" ||
			strings.HasPrefix(arg, "-test.run=") || strings.HasPrefix(arg, "-test.list=") {
			return true
		}
	}
	return false
}

func runAcceptanceSuite() int {
	executable, err := os.Executable()
	if err != nil {
		return failAcceptanceSetup("resolve test executable", err, nil)
	}
	kit, out, err := buildAcceptanceKit(executable)
	if err != nil {
		return failAcceptanceSetup("build leftlane", err, out)
	}
	defer func() { _ = os.Remove(kit) }()

	tests, out, err := listAcceptanceTests(executable)
	if err != nil {
		return failAcceptanceSetup("list acceptance tests", err, out)
	}
	known, err := readKnownFailures(filepath.Join(repoRoot(), "acceptance", "known_failures.txt"))
	if err != nil {
		return failAcceptanceSetup("read known failures", err, nil)
	}
	if runAcceptanceTests(executable, tests, known) {
		return 0
	}
	return 1
}

func buildAcceptanceKit(executable string) (string, []byte, error) {
	kit := executable + ".leftlane"
	build := proc.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", kit, "./cmd/leftlane")
	build.Dir = repoRoot()
	out, err := build.CombinedOutput()
	return kit, out, err
}

func listAcceptanceTests(executable string) ([]string, []byte, error) {
	list := proc.Command(executable, "-test.list=^Test")
	listed, err := list.CombinedOutput()
	if err != nil {
		return nil, listed, err
	}
	tests := make([]string, 0)
	for _, line := range strings.Split(string(listed), "\n") {
		if strings.HasPrefix(line, "Test") {
			tests = append(tests, strings.TrimSpace(line))
		}
	}
	return tests, nil, nil
}

func failAcceptanceSetup(label string, err error, out []byte) int {
	fmt.Fprintf(os.Stderr, "%s: %v\n%s", label, err, out)
	return 1
}

func runAcceptanceTests(executable string, tests []string, known map[string]struct{}) bool {
	seen := make(map[string]bool, len(tests))
	failed := false
	for _, name := range tests {
		seen[name] = true
		_, expectedFailure := known[name]
		failed = !runAcceptanceTest(executable, name, expectedFailure) || failed
	}
	for name := range known {
		if !seen[name] {
			fmt.Fprintf(os.Stderr, "known failure has no test: %s\n", name)
			failed = true
		}
	}
	return !failed
}

func runAcceptanceTest(executable, name string, expectedFailure bool) bool {
	cmd := proc.Command(executable, "-test.run=^"+regexp.QuoteMeta(name)+"$", "-test.v")
	cmd.Dir = repoRoot()
	out, runErr := cmd.CombinedOutput()
	if resultAllowed(runErr, expectedFailure) {
		if expectedFailure {
			fmt.Printf("ok    %s (known failure)\n", name)
		} else {
			fmt.Printf("ok    %s\n", name)
		}
		return true
	}
	if expectedFailure {
		fmt.Printf("FAIL  %s passed but remains in known_failures.txt\n", name)
	} else {
		fmt.Printf("FAIL  %s\n", name)
	}
	if len(out) > 0 {
		if _, err := fmt.Fprint(os.Stdout, string(out)); err != nil {
			fmt.Fprintf(os.Stderr, "write test output: %v\n", err)
			return false
		}
	}
	return false
}

func resultAllowed(testErr error, expectedFailure bool) bool {
	return (testErr == nil && !expectedFailure) || (testErr != nil && expectedFailure)
}

func readKnownFailures(path string) (map[string]struct{}, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read known failures: %w", err)
	}
	known := make(map[string]struct{})
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			known[line] = struct{}{}
		}
	}
	return known, nil
}

func TestKnownFailureClassification(t *testing.T) {
	cases := []struct {
		name            string
		testErr         error
		expectedFailure bool
		allowed         bool
	}{
		{name: "listed failure still fails", testErr: fmt.Errorf("regression remains"), expectedFailure: true, allowed: true},
		{name: "listed failure passed", expectedFailure: true, allowed: false},
		{name: "ordinary test passed", allowed: true},
		{name: "ordinary test failed", testErr: fmt.Errorf("unexpected failure"), allowed: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resultAllowed(tc.testErr, tc.expectedFailure); got != tc.allowed {
				t.Fatalf("resultAllowed() = %t, want %t", got, tc.allowed)
			}
		})
	}
}

func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(file))
}

func shellEntryPoint(root string) entryPoint {
	return entryPoint{root: root}
}

func binaryEntryPoint(root, binary string) entryPoint {
	return entryPoint{root: root, binary: binary}
}

func (e entryPoint) command(ctx context.Context, name string, args ...string) *exec.Cmd {
	if e.binary != "" {
		return exec.CommandContext(ctx, e.binary, append([]string{name}, args...)...)
	}
	paths := map[string]string{
		"check":    "scripts/check.sh",
		"upkeep":   "scripts/upkeep.sh",
		"land":     "scripts/land.sh",
		"stop":     "scripts/stop.sh",
		"verify":   "verify.sh",
		"try":      "scripts/try.sh",
		"limit":    "scripts/limit",
		"snapshot": "snapshot.sh",
		"update":   "update.sh",
	}
	path, ok := paths[name]
	if !ok {
		return exec.CommandContext(ctx, "false")
	}
	if name == "limit" {
		return exec.CommandContext(ctx, "perl", append([]string{filepath.Join(e.root, path)}, args...)...)
	}
	return exec.CommandContext(ctx, "sh", append([]string{filepath.Join(e.root, path)}, args...)...)
}

func kitBinary(t *testing.T) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	kit := executable + ".leftlane"
	if _, err := os.Stat(kit); err == nil {
		return kit
	}
	dir, err := os.MkdirTemp("", "leftlane-acceptance-build-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	kit = filepath.Join(dir, "leftlane")
	cmd := proc.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", kit, "./cmd/leftlane")
	cmd.Dir = repoRoot()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build leftlane: %v\n%s", err, out)
	}
	return kit
}

func (e entryPoint) run(ctx context.Context, env map[string]string, name string, args ...string) ([]byte, error) {
	return e.runFrom(ctx, e.root, env, name, args...)
}

func (e entryPoint) runFrom(ctx context.Context, dir string, env map[string]string, name string, args ...string) ([]byte, error) {
	cmd := e.command(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = mergedEnv(os.Environ(), env)
	return cmd.CombinedOutput()
}

func newFixture(t *testing.T, branch string) *fixture {
	t.Helper()
	root, err := os.MkdirTemp("", "leftlane-acceptance-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })

	f := &fixture{
		root:    root,
		project: filepath.Join(root, "project"),
		remote:  filepath.Join(root, "remote.git"),
		hub:     filepath.Join(root, "hub"),
		binDir:  filepath.Join(root, "bin"),
	}
	if err := os.MkdirAll(f.hub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(f.binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "init", "-q", "--bare", "-b", branch, f.remote)
	if err := testutil.InitGitRepo(f.project, branch); err != nil {
		t.Fatal(err)
	}
	gitRun(t, f.project, "remote", "add", "origin", f.remote)
	if _, err := testutil.WriteExecutable(f.binDir, "gh", "#!/bin/sh\necho \"$*\" >>\"$GH_LOG\"\nexit 1\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := testutil.WriteExecutable(f.binDir, "agent", "#!/bin/sh\nexit 0\n"); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) baseEnv(extra map[string]string) map[string]string {
	env := map[string]string{
		"PATH":                f.binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HUB":                 f.hub,
		"GH_LOG":              filepath.Join(f.hub, "gh.log"),
		"AGENT":               filepath.Join(f.binDir, "agent"),
		"GIT_CONFIG_GLOBAL":   "/dev/null",
		"GIT_TERMINAL_PROMPT": "0",
		"GIT_AUTHOR_NAME":     "acceptance",
		"GIT_AUTHOR_EMAIL":    "acceptance@example.invalid",
		"GIT_COMMITTER_NAME":  "acceptance",
		"GIT_COMMITTER_EMAIL": "acceptance@example.invalid",
	}
	for key, value := range extra {
		env[key] = value
	}
	return env
}

func (f *fixture) addProjectFile(t *testing.T, name, content string) {
	t.Helper()
	writeFile(t, f.project, name, content, 0o644)
}

func (f *fixture) commitAndPush(t *testing.T, message string) {
	t.Helper()
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", message)
	gitRun(t, f.project, "push", "-q", "origin", "HEAD")
}

func gitRun(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	cmd := proc.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = mergedEnv(os.Environ(), map[string]string{
		"GIT_CONFIG_GLOBAL":   "/dev/null",
		"GIT_TERMINAL_PROMPT": "0",
		"GIT_AUTHOR_NAME":     "acceptance",
		"GIT_AUTHOR_EMAIL":    "acceptance@example.invalid",
		"GIT_COMMITTER_NAME":  "acceptance",
		"GIT_COMMITTER_EMAIL": "acceptance@example.invalid",
	})
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func writeFile(t *testing.T, root, name, content string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func mergedEnv(base []string, overrides map[string]string) []string {
	values := make(map[string]string, len(base)+len(overrides))
	for _, item := range base {
		key, value, ok := strings.Cut(item, "=")
		if ok {
			values[key] = value
		}
	}
	for key, value := range overrides {
		values[key] = value
	}
	result := make([]string, 0, len(values))
	for key, value := range values {
		result = append(result, key+"="+value)
	}
	return result
}

func shellStatus(err error) int {
	if err == nil {
		return 0
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode()
	}
	return -1
}
