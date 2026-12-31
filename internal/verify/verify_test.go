//go:build unix

package verify

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arnelkujevic/leftlane/internal/snapshot"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, out)
	}
	return string(out)
}

func treeDigest(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s|%o|%d\n", rel, info.Mode(), info.Size())
		if !d.IsDir() && info.Mode().IsRegular() {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			h.Write(sum[:])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestParseGitHubRepo(t *testing.T) {
	cases := map[string]string{
		"https://github.com/org/repo":            "org/repo",
		"https://github.com/org/repo.git":        "org/repo",
		"https://github.com/org/repo.git/":       "org/repo",
		"ssh://git@github.com/org/repo.git":      "org/repo",
		"git@github.com:org/repo.git":            "org/repo",
		"https://notgithub.com/org/repo.git":     "",
		"https://github.com.evil/org/repo.git":   "",
		"http://github.com/org/repo.git":         "",
		"file:///tmp/org/repo.git":               "",
		"git@gitlab.com:org/repo.git":            "",
		"https://github.com/onlyone":             "",
		"https://github.com/org/repo/extra/path": "",
	}
	for input, want := range cases {
		if got := ParseGitHubRepo(input); got != want {
			t.Fatalf("ParseGitHubRepo(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestDecodePaginatedRules(t *testing.T) {
	page1 := `[{"type":"deletion","ruleset_id":1}]`
	page2 := `[{"type":"non_fast_forward","ruleset_id":2}]`
	rules, err := decodePaginatedRules([]byte(page1 + "\n" + page2 + "\n"))
	if err != nil || len(rules) != 2 {
		t.Fatalf("multi-page decode: rules=%v err=%v", rules, err)
	}
	for name, bad := range map[string]string{
		"empty":         "",
		"whitespace":    "   \n",
		"object":        `{"type":"deletion"}`,
		"partial":       `[{"type":"deletion"}`,
		"second_bad":    `[{"type":"deletion"}] {"oops":1}`,
		"trailing_junk": `[{"type":"deletion"}] garbage`,
	} {
		if _, err := decodePaginatedRules([]byte(bad)); err == nil {
			t.Fatalf("%s: expected error for %q", name, bad)
		}
	}
}

func TestTeamParityAndEdgeCases(t *testing.T) {
	root := repoRoot(t)
	tmp := t.TempDir()
	proj := filepath.Join(tmp, "team")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, proj, "init", "-q")
	runGit(t, proj, "remote", "add", "origin", "https://github.com/nobody/refunds.git")

	mockGH := `#!/bin/sh
case "$2" in
repos/nobody/refunds)
  [ ! -f "$HUB/fail-repo" ] || exit 1
  echo '{"default_branch":"trunk","security_and_analysis":{"secret_scanning":{"status":"enabled"},"secret_scanning_push_protection":{"status":"enabled"}}}' ;;
*/code-scanning/default-setup) echo '{"state":"configured"}' ;;
*/vulnerability-alerts) echo '{}' ;;
*/automated-security-fixes) echo '{}' ;;
*/private-vulnerability-reporting) echo '{}' ;;
*/rules/branches/trunk)
  [ ! -f "$HUB/fail-rules" ] || exit 1
  cat "$HUB/rules" ;;
*/rulesets/7)
  [ -f "$HUB/details" ] || exit 1
  cat "$HUB/details" ;;
*/rulesets/8)
  echo '{"bypass_actors":[]}' ;;
*/git/trees/trunk?recursive=1)
  cat "$HUB/tree" ;;
*/contents/.github/CODEOWNERS?ref=trunk)
  cat "$HUB/owners" ;;
*/codeowners/errors?ref=trunk)
  cat "$HUB/co-errors" ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(proj, "gh"), []byte(mockGH), 0o755); err != nil {
		t.Fatal(err)
	}

	rawRuleset, err := os.ReadFile(filepath.Join(root, "ruleset.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rs struct {
		Rules []map[string]any `json:"rules"`
	}
	if err := json.Unmarshal(rawRuleset, &rs); err != nil {
		t.Fatal(err)
	}
	for _, r := range rs.Rules {
		r["ruleset_id"] = 7
		if r["type"] == "pull_request" {
			p := r["parameters"].(map[string]any)
			p["required_approving_review_count"] = 2
			p["require_code_owner_review"] = true
		}
	}
	baseBytes, _ := json.Marshal(rs.Rules)

	resetFixtures := func() {
		_ = os.Remove(filepath.Join(proj, "fail-repo"))
		_ = os.Remove(filepath.Join(proj, "fail-rules"))
		_ = os.WriteFile(filepath.Join(proj, "rules"), baseBytes, 0o600)
		_ = os.WriteFile(filepath.Join(proj, "owners"), []byte("* @reviewers\n"), 0o600)
		_ = os.WriteFile(filepath.Join(proj, "details"), []byte(`{"bypass_actors":[]}`), 0o600)
		_ = os.WriteFile(filepath.Join(proj, "tree"), []byte(`{"truncated":false,"tree":[{"path":"REVIEW.md","type":"blob"},{"path":".github/CODEOWNERS","type":"blob"},{"path":"scripts/check.sh","type":"blob"}]}`), 0o600)
		_ = os.WriteFile(filepath.Join(proj, "co-errors"), []byte(`{"errors":[]}`), 0o600)
		runGit(t, proj, "remote", "set-url", "origin", "https://github.com/nobody/refunds.git")
	}

	env := setEnv(setEnv(os.Environ(), "PATH", proj+":"+os.Getenv("PATH")), "HUB", proj)

	runPair := func(name string, wantExit int, wantSub string, compareShell bool) {
		t.Helper()
		var goOut, goErr bytes.Buffer
		goCode := Run(Options{
			KitDir:     root,
			ProjectDir: proj,
			Team:       true,
			Stdout:     &goOut,
			Stderr:     &goErr,
			Env:        env,
		})
		if goCode != wantExit || !strings.Contains(goOut.String(), wantSub) {
			t.Fatalf("%s (Go): exit=%d want=%d wantSub=%q\nstdout:\n%s\nstderr:\n%s",
				name, goCode, wantExit, wantSub, goOut.String(), goErr.String())
		}
		if compareShell {
			cmd := exec.Command("sh", filepath.Join(root, "verify.sh"), "--team", proj)
			cmd.Env = env
			var shOutBuf, shErrBuf bytes.Buffer
			cmd.Stdout = &shOutBuf
			cmd.Stderr = &shErrBuf
			shErr := cmd.Run()
			shCode := 0
			if shErr != nil {
				if ee, ok := shErr.(*exec.ExitError); ok {
					shCode = ee.ExitCode()
				} else {
					t.Fatalf("%s (sh): %v", name, shErr)
				}
			}
			if shCode != goCode || shOutBuf.String() != goOut.String() {
				t.Fatalf("%s parity mismatch:\nexit go=%d sh=%d\n--- go ---\n%s--- sh ---\n%s--- sh stderr ---\n%s",
					name, goCode, shCode, goOut.String(), shOutBuf.String(), shErrBuf.String())
			}
		}
	}

	resetFixtures()
	runPair("https_good", 0, "minimum approvals: 2", true)

	resetFixtures()
	runGit(t, proj, "remote", "set-url", "origin", "git@github.com:nobody/refunds.git")
	runPair("ssh_git_good", 0, "minimum approvals: 2", true)

	resetFixtures()
	runGit(t, proj, "remote", "set-url", "origin", "ssh://git@github.com/nobody/refunds.git")
	runPair("ssh_url_good", 0, "minimum approvals: 2", true)

	resetFixtures()
	runGit(t, proj, "remote", "set-url", "origin", "https://notgithub.com/nobody/refunds.git")
	runPair("lookalike_origin", 1, "blocked    team: GitHub origin required", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "fail-repo"), []byte("1"), 0o600)
	runPair("api_repo_fail", 1, "blocked    team: default branch unknown", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "fail-rules"), []byte("1"), 0o600)
	runPair("api_rules_fail", 1, "blocked    team: effective rules unknown", true)

	resetFixtures()
	zero := make([]map[string]any, len(rs.Rules))
	for i, r := range rs.Rules {
		b, _ := json.Marshal(r)
		var cp map[string]any
		_ = json.Unmarshal(b, &cp)
		if cp["type"] == "pull_request" {
			cp["parameters"].(map[string]any)["required_approving_review_count"] = 0
		}
		zero[i] = cp
	}
	zb, _ := json.Marshal(zero)
	_ = os.WriteFile(filepath.Join(proj, "rules"), zb, 0o600)
	runPair("zero_approvals", 1, "blocked    minimum approvals: 0", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "owners"), []byte("* @reviewers\n/scripts/check.sh\n"), 0o600)
	runPair("codeowners_unowned_file", 1, "blocked    owner coverage missing: scripts/check.sh", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "owners"), []byte("* @reviewers\n/scripts\n"), 0o600)
	runPair("codeowners_unowned_dir", 1, "blocked    owner coverage missing: scripts/check.sh", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "owners"), []byte("*.sh @reviewers\n"), 0o600)
	runPair("codeowners_unsupported_glob", 1, "blocked    owner coverage: unknown or owner review not required", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "co-errors"), []byte(`{"errors":[{"kind":"syntax"}]}`), 0o600)
	runPair("codeowners_api_errors", 1, "blocked    owner coverage: unknown or owner review not required", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "tree"), []byte(`{"truncated":true,"tree":[]}`), 0o600)
	runPair("truncated_tree", 1, "blocked    owner coverage: unknown or owner review not required", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "details"), []byte(`{"bypass_actors":[{"actor_type":"Team","bypass_mode":"always"}]}`), 0o600)
	runPair("bypass_actor", 1, "blocked    bypass permissions for ruleset 7: Team always", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "details"), []byte(`{}`), 0o600)
	runPair("bypass_missing", 1, "blocked    bypass permissions for ruleset 7: unknown", true)

	resetFixtures()
	_ = os.Remove(filepath.Join(proj, "details"))
	runPair("bypass_api_fail", 1, "blocked    bypass permissions for ruleset 7: unknown", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "rules"), append(baseBytes, []byte("\n[{\"type\":\"deletion\",\"ruleset_id\":8}]\n")...), 0o600)
	runPair("multipage_valid", 0, "bypass permissions for ruleset 8: none", true)

	resetFixtures()
	_ = os.WriteFile(filepath.Join(proj, "rules"), append(baseBytes, []byte("\n[{\"type\":\"deletion\"")...), 0o600)
	runPair("partial_page", 1, "blocked    team: effective rules unknown", true)

	resetFixtures()
	noID := `[{"type":"deletion"}]`
	_ = os.WriteFile(filepath.Join(proj, "rules"), []byte(noID), 0o600)
	runPair("missing_ruleset_id", 1, "blocked    bypass permissions: unknown", true)
}

func makeFixtureProject(t *testing.T, root, binary string) (proj, shellProj, toolDir, noTestsPatch, faultPatch string) {
	t.Helper()
	tmp := t.TempDir()
	proj = filepath.Join(tmp, "proj")
	toolDir = filepath.Join(tmp, "tool")
	if err := os.MkdirAll(filepath.Join(proj, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, ".github/workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	toolScript := "#!/bin/sh\ngrep -q '^test' \"$1\" || { echo \"0 tests\"; exit 0; }\n. ./rule.txt; [ \"$(refund 500 900)\" = 500 ] && echo \"1 test passed\"\n"
	if err := os.WriteFile(filepath.Join(toolDir, "refundtest"), []byte(toolScript), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(proj, "rule.txt"), []byte("refund() { echo $(($1 < $2 ? $1 : $2)); }\n"), 0o644)
	_ = os.WriteFile(filepath.Join(proj, "cases.txt"), []byte("test refund is capped\n"), 0o644)
	config := `{"files":["leftlane.json"],"directories":["scripts",".github",".githooks",".agents",".claude",".codex",".gemini"],"tests":"(^|/)(tests?|__tests__|spec)/|[._-](test|spec)s?[.][a-z]+$","key":"(gh[opsur]_|github_pat_|sk-ant-|sk-proj-|AKIA|xox[bp]-)[A-Za-z0-9_-]{16}","deny":["git push --force"],"seconds":{"suite":1,"stop":2,"hook":3,"check":5,"agent":3600,"checks":1800,"ci":600},"check":["sh","scripts/check.sh"],"try":["sh","scripts/try.sh"]}`
	_ = os.WriteFile(filepath.Join(proj, "leftlane.json"), []byte(config), 0o644)
	if err := os.WriteFile(filepath.Join(proj, "leftlane"), []byte("#!/bin/sh\nexec \""+binary+"\" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", filepath.Join(root, "leftlane.pin"), filepath.Join(proj, "leftlane.pin")).CombinedOutput(); err != nil {
		t.Fatalf("copy pin: %v\n%s", err, out)
	}
	runGit(t, proj, "init", "-q", "-b", "main")
	runGit(t, proj, "add", "-A")
	runGit(t, proj, "commit", "-qm", "Before setup")

	copyFixtureScaffold(t, root, proj)
	rewriteFixtureHooks(t, proj)
	copyFixtureWorkflow(t, root, proj)
	fakePat := "ghp_" + "[A-Za-z0-9]{36}"
	checkSH := fmt.Sprintf("#!/bin/sh\ncd \"$(dirname \"$0\")/..\" || exit 1\ngit ls-files -co --exclude-standard | xargs grep -lE '%s' && { echo \"token found\"; exit 1; }\nred=0\nout=$(refundtest cases.txt 2>&1) || { echo \"$out\"; red=1; }\necho \"$out\" | grep -Eq '^[1-9][0-9]* test' || { echo \"no test passed\"; red=1; }\nexit $red\n", fakePat)
	_ = os.WriteFile(filepath.Join(proj, "scripts/check.sh"), []byte(checkSH), 0o755)
	_ = os.WriteFile(filepath.Join(proj, "scripts/try.sh"), []byte("cd \"$(dirname \"$0\")/..\" || exit 1\nrefundtest cases.txt\n"), 0o755)
	if out, err := exec.Command("sh", filepath.Join(root, "snapshot.sh"), proj).CombinedOutput(); err != nil {
		t.Fatalf("snapshot.sh: %v\n%s", err, out)
	}
	wf := "on:\n  pull_request:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  check:\n    runs-on: ubuntu-latest\n    timeout-minutes: 10\n    steps:\n      - uses: actions/checkout@0123456789abcdef0123456789abcdef01234567\n      - run: sh scripts/check.sh\n      - run: sh scripts/try.sh\n"
	_ = os.WriteFile(filepath.Join(proj, ".github/workflows/check.yml"), []byte(wf), 0o644)
	_ = os.WriteFile(filepath.Join(proj, "AGENTS.md"), []byte("Refunds.\n\n```sh\n# all\nsh scripts/check.sh\n```\n"), 0o644)
	_ = os.WriteFile(filepath.Join(proj, "CLAUDE.md"), []byte("@AGENTS.md\n"), 0o644)
	_ = os.WriteFile(filepath.Join(proj, ".gitignore"), []byte(".env\n.env.*\n!.env.example\n"), 0o644)
	_ = os.WriteFile(filepath.Join(proj, ".gitattributes"), []byte("leftlane text eol=lf\nleftlane.pin text eol=lf\nleftlane.json text eol=lf\n.githooks/* text eol=lf\nscripts/*.sh text eol=lf\nscripts/limit text eol=lf\nscripts/agent text eol=lf\n"), 0o644)
	runGit(t, proj, "add", "-A")
	runGit(t, proj, "commit", "-qm", "Set up")
	shellProj = proj
	proj = filepath.Join(tmp, "proj-go")
	if out, err := exec.Command("cp", "-R", shellProj, proj).CombinedOutput(); err != nil {
		t.Fatalf("copy shell fixture: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(proj, "leftlane"), []byte("#!/bin/sh\nexec \""+binary+"\" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", filepath.Join(root, "leftlane.pin"), filepath.Join(proj, "leftlane.pin")).CombinedOutput(); err != nil {
		t.Fatalf("copy pin: %v\n%s", err, out)
	}
	if err := snapshot.Write(root, proj); err != nil {
		t.Fatalf("snapshot.Write: %v", err)
	}
	runGit(t, proj, "add", "-A")
	runGit(t, proj, "commit", "-qm", "Add bootstrap files")

	noTestsPatch = filepath.Join(tmp, "no-tests.patch")
	_ = os.WriteFile(filepath.Join(proj, "cases.txt"), []byte("skip refund is capped\n"), 0o644)
	_ = os.WriteFile(noTestsPatch, []byte(runGit(t, proj, "diff")), 0o644)
	runGit(t, proj, "checkout", "-q", "cases.txt")

	faultPatch = filepath.Join(tmp, "fault.patch")
	_ = os.WriteFile(filepath.Join(proj, "rule.txt"), []byte("refund() { echo $2; }\n"), 0o644)
	_ = os.WriteFile(faultPatch, []byte(runGit(t, proj, "diff")), 0o644)
	runGit(t, proj, "checkout", "-q", "rule.txt")
	return proj, shellProj, toolDir, noTestsPatch, faultPatch
}

func copyFixtureScaffold(t *testing.T, root, proj string) {
	t.Helper()
	copy := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("cp", args...).CombinedOutput(); err != nil {
			t.Fatalf("cp %v: %v\n%s", args, err, out)
		}
	}
	copy("-R", filepath.Join(root, ".githooks"), filepath.Join(root, ".agents"), filepath.Join(root, ".claude"), filepath.Join(root, ".codex"), filepath.Join(root, ".gemini"), filepath.Join(root, "opencode.json"), proj+"/")
	for _, name := range []string{"stop.sh", "limit", "agent", "land.sh", "upkeep.sh", "resolve-cli.sh"} {
		copy("-p", filepath.Join(root, "scripts", name), filepath.Join(proj, "scripts"))
	}
	_ = os.MkdirAll(filepath.Join(proj, ".github/ISSUE_TEMPLATE"), 0o755)
	for _, name := range []string{"task.yml", "bug.yml", "epic.yml"} {
		copy(filepath.Join(root, ".github/ISSUE_TEMPLATE", name), filepath.Join(proj, ".github/ISSUE_TEMPLATE"))
	}
	for _, name := range []string{"dependabot.yml", "PULL_REQUEST_TEMPLATE.md"} {
		copy(filepath.Join(root, ".github", name), filepath.Join(proj, ".github"))
	}
}

func rewriteFixtureHooks(t *testing.T, proj string) {
	t.Helper()
	for _, rel := range []string{".claude/settings.json", ".codex/hooks.json", ".gemini/settings.json"} {
		path := filepath.Join(proj, rel)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(data), "./leftlane hook stop", "sh scripts/stop.sh")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func copyFixtureWorkflow(t *testing.T, root, proj string) {
	t.Helper()
	for _, rel := range []string{".github/workflows/copilot-setup-steps.yml", ".github/agents/maintainer.agent.md", ".github/copilot-instructions.md"} {
		dest := filepath.Join(proj, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("cp", filepath.Join(root, filepath.FromSlash(rel)), dest).CombinedOutput(); err != nil {
			t.Fatalf("cp %s: %v\n%s", rel, err, out)
		}
	}
}

func slowestPhase(tsvPath string) (string, float64) {
	data, err := os.ReadFile(tsvPath)
	if err != nil {
		return "none", 0
	}
	var slowName string
	var slowVal float64
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 4 {
			continue
		}
		v, err := strconv.ParseFloat(fields[1], 64)
		if err != nil {
			continue
		}
		if v >= slowVal {
			slowVal = v
			slowName = fields[0]
		}
	}
	return slowName, slowVal
}

func TestProjectParityNoWritesAndTimings(t *testing.T) {
	root := repoRoot(t)
	binary := filepath.Join(t.TempDir(), "leftlane")
	build := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-o", binary, "./cmd/leftlane")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build leftlane: %v\n%s", err, out)
	}
	proj, shellProj, toolDir, noTests, fault := makeFixtureProject(t, root, binary)
	beforeDigest := treeDigest(t, proj)
	beforeHead := strings.TrimSpace(runGit(t, proj, "rev-parse", "HEAD"))

	goTDir := t.TempDir()
	shTDir := t.TempDir()
	baseEnv := setEnv(setEnv(os.Environ(), "PATH", toolDir+":"+os.Getenv("PATH")), "HANG", "1")
	goEnv := setEnv(setEnv(baseEnv, "LEFTLANE_TIMINGS", goTDir), "SECRET_PROBE", "do-not-log-999")
	shEnv := setEnv(setEnv(baseEnv, "LEFTLANE_TIMINGS", shTDir), "SECRET_PROBE", "do-not-log-999")

	var goOut, goErr bytes.Buffer
	gt0 := time.Now()
	goCode := Run(Options{
		KitDir:     root,
		ProjectDir: proj,
		Tool:       "refundtest",
		Patches:    []string{noTests, fault},
		Stdout:     &goOut,
		Stderr:     &goErr,
		Env:        goEnv,
	})
	goElapsed := time.Since(gt0)

	cmd := exec.Command("sh", filepath.Join(root, "verify.sh"), "--tool", "refundtest", shellProj, noTests, fault)
	cmd.Env = shEnv
	st0 := time.Now()
	shOut, shErr := cmd.CombinedOutput()
	shElapsed := time.Since(st0)
	shCode := 0
	if shErr != nil {
		if ee, ok := shErr.(*exec.ExitError); ok {
			shCode = ee.ExitCode()
		} else {
			t.Fatalf("verify.sh: %v", shErr)
		}
	}

	if goCode != 0 || shCode != 0 {
		t.Fatalf("good project exit go=%d sh=%d\n--- go ---\n%s\n--- sh ---\n%s", goCode, shCode, goOut.String(), shOut)
	}
	for _, want := range []string{
		"clear      no-tests.patch: check is red",
		"clear      fault.patch: check is red",
		"clear      without refundtest: check is red",
		"clear      refundtest hangs: stopped with all it started, and sent back",
		"clear      push to main: refused",
		"clear      push with a key in an older commit: refused",
		"clear      token in a new file: check is red and names it",
		"clear      after three tries it may stop, and says that it is red",
		"0 blocked,",
	} {
		if !strings.Contains(goOut.String(), want) {
			t.Fatalf("Go output missing %q:\n%s", want, goOut.String())
		}
		if !strings.Contains(string(shOut), want) {
			t.Fatalf("Shell output missing %q:\n%s", want, shOut)
		}
	}

	// Verify exact class counts match between Go and shell
	countPrefix := func(text, prefix string) int {
		n := 0
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(line, prefix) {
				n++
			}
		}
		return n
	}
	for _, pfx := range []string{"clear      ", "blocked    ", "your turn  "} {
		gc, sc := countPrefix(goOut.String(), pfx), countPrefix(string(shOut), pfx)
		if gc != sc {
			t.Fatalf("class count %q mismatch: go=%d sh=%d\n--- go ---\n%s\n--- sh ---\n%s", pfx, gc, sc, goOut.String(), shOut)
		}
	}

	// Verify timings TSV has no path or secret leak
	goTSV, err := os.ReadFile(filepath.Join(goTDir, "verify.tsv"))
	if err != nil || len(goTSV) == 0 {
		t.Fatalf("missing Go verify.tsv: err=%v", err)
	}
	if strings.Contains(string(goTSV), proj) || strings.Contains(string(goTSV), "do-not-log-999") {
		t.Fatalf("Go verify.tsv leaked path or secret:\n%s", goTSV)
	}
	gSlowName, gSlow := slowestPhase(filepath.Join(goTDir, "verify.tsv"))
	sSlowName, sSlow := slowestPhase(filepath.Join(shTDir, "verify.tsv"))
	t.Logf("total: go=%s sh=%s | slowest phase: go=%s(%.3fs) sh=%s(%.3fs)", goElapsed.Round(time.Millisecond), shElapsed.Round(time.Millisecond), gSlowName, gSlow, sSlowName, sSlow)

	// Verify zero writes to target project
	afterDigest := treeDigest(t, proj)
	afterHead := strings.TrimSpace(runGit(t, proj, "rev-parse", "HEAD"))
	if afterDigest != beforeDigest || afterHead != beforeHead {
		t.Fatalf("verify wrote to target project: head %s->%s digest %s->%s", beforeHead, afterHead, beforeDigest, afterDigest)
	}

	// Planted forged snapshot
	instPath := filepath.Join(proj, ".agents/installed")
	origInst, _ := os.ReadFile(instPath)
	forged := strings.Replace(string(origInst), "scripts/stop.sh", "scripts/forged.sh", 1)
	_ = os.WriteFile(instPath, []byte(forged), 0o644)
	runGit(t, proj, "add", ".agents/installed")
	runGit(t, proj, "commit", "-qm", "Forged snapshot")
	var forgedOut bytes.Buffer
	if code := Run(Options{KitDir: root, ProjectDir: proj, Tool: "refundtest", Patches: []string{noTests, fault}, Stdout: &forgedOut, Env: baseEnv}); code != 1 || !strings.Contains(forgedOut.String(), "blocked    snapshot: does not match what was installed") {
		t.Fatalf("forged snapshot not caught: exit=%d\n%s", code, forgedOut.String())
	}

	// Planted broken project check (must exit 1 early)
	_ = os.WriteFile(instPath, origInst, 0o644)
	_ = os.WriteFile(filepath.Join(proj, "rule.txt"), []byte("refund() { echo $2; }\n"), 0o644)
	runGit(t, proj, "add", ".agents/installed", "rule.txt")
	runGit(t, proj, "commit", "-qm", "Broken check")
	var brokenOut bytes.Buffer
	if code := Run(Options{KitDir: root, ProjectDir: proj, Tool: "refundtest", Patches: []string{noTests, fault}, Stdout: &brokenOut, Env: baseEnv}); code != 1 || !strings.Contains(brokenOut.String(), "blocked    good code: check is red, so the rest was not tried") {
		t.Fatalf("broken check not caught: exit=%d\n%s", code, brokenOut.String())
	}
}
