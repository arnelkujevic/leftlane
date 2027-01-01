package acceptance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestLandRequiresApprovalBeforeMerging(t *testing.T) {
	kit := kitBinary(t)
	f, env, base := newLandFixture(t, 36, map[string]string{"review": "NONE\n"}, kit)
	writeFile(t, f.project, "user-edit", "keep me\n", 0o644)
	entry := shellEntryPoint(f.project)
	out, err := entry.run(context.Background(), env, "land", "36")
	if shellStatus(err) != 1 {
		t.Fatalf("unapproved PR exited %d, want 1: %s", shellStatus(err), out)
	}
	if _, err := os.Stat(filepath.Join(f.hub, "36", "merged")); !os.IsNotExist(err) {
		t.Fatalf("unapproved PR was merged: %v", err)
	}
	if got := trimLine(string(gitRun(t, f.project, "ls-remote", "origin", "refs/heads/main"))); got[:40] != trimLine(base) {
		t.Fatalf("unapproved PR moved main from %s to %s", trimLine(base), trimLine(got))
	}

	writeFile(t, f.hub, "36/review", "APPROVED\n", 0o644)
	writeFile(t, f.hub, "36/stale", "", 0o644)
	out, code := runLand(t, f, env, 36)
	if code != 1 || !os.IsNotExist(landMergeAttempt(f, 36)) {
		t.Fatalf("stale final head was not rejected: exit=%d output=%s", code, out)
	}
	if got := trimLine(string(gitRun(t, f.remote, "rev-parse", "main"))); got != base {
		t.Fatalf("stale approval moved main to %s", got)
	}
	if err := os.Remove(filepath.Join(f.hub, "36", "stale")); err != nil {
		t.Fatal(err)
	}
	out, err = entry.run(context.Background(), env, "land", "36")
	if err != nil {
		t.Fatalf("approved retry failed: %v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(f.hub, "36", "merged")); err != nil {
		t.Fatalf("approved PR did not merge: %v", err)
	}
	if got := string(gitRun(t, f.project, "--git-dir", f.remote, "show", "main:candidate.txt")); got != "candidate\n" {
		t.Fatalf("merged tree contains %q, want approved change", got)
	}
	if got := string(gitRun(t, f.project, "branch", "--show-current")); trimLine(got) != "main" {
		t.Fatalf("land changed the user's branch to %q", trimLine(got))
	}
	got, err := os.ReadFile(filepath.Join(f.project, "user-edit"))
	if err != nil || string(got) != "keep me\n" {
		t.Fatalf("land changed the user's uncommitted file to %q: %v", got, err)
	}
	if got := string(gitRun(t, f.project, "worktree", "list", "--porcelain")); countWorktrees(got) != 1 {
		t.Fatalf("land left worktrees behind: %s", got)
	}
}

func landMergeAttempt(f *fixture, number int) error {
	_, err := os.Stat(filepath.Join(f.hub, strconv.Itoa(number), "attempted"))
	return err
}

func TestLandUsesPinnedCLIWithoutDevelopmentTools(t *testing.T) {
	kit := kitBinary(t)
	f, env, _ := newLandFixture(t, 37, map[string]string{"review": "APPROVED\n"}, kit)
	for _, tool := range []string{"go", "perl", "jq"} {
		writeFile(t, f.binDir, tool, "#!/bin/sh\necho $0 >>\"$GH/hits\"\nexit 99\n", 0o755)
	}
	env["LAND_CLI"] = filepath.Join(f.binDir, "missing")
	if out, code := runLand(t, f, env, 37); code != 2 || !os.IsNotExist(landMergeAttempt(f, 37)) {
		t.Fatalf("missing CLI did not stop land: exit=%d output=%s", code, out)
	}
	writeFile(t, f.binDir, "resolve", "#!/bin/sh\n[ \"$1\" = dist ] || exit 2\necho \"$CLI_PATH\"\n", 0o755)
	pin := []string{filepath.Join(f.binDir, "resolve"), f.hub, "0.3.0", filepath.Join(f.hub, "manifest")}
	writeFile(t, f.hub, "manifest", "", 0o644)
	writeFile(t, f.project, ".git/agent-cli", strings.Join(pin, "\n")+"\n", 0o644)
	env["LAND_CLI"] = ""
	env["CLI_PATH"] = kit
	if out, code := runLand(t, f, env, 37); code != 0 {
		t.Fatalf("pinned land exited %d: %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(f.hub, "37", "merged")); err != nil {
		t.Fatal(err)
	}
	if hits, err := os.ReadFile(filepath.Join(f.hub, "hits")); !os.IsNotExist(err) {
		t.Fatalf("development tools invoked: %s err=%v", hits, err)
	}
}

func TestLandRefusesUnsafePullRequests(t *testing.T) {
	kit := kitBinary(t)
	cases := []struct {
		name     string
		settings map[string]string
		main     map[string]string
		env      map[string]string
	}{
		{name: "draft", settings: map[string]string{"draft": "true\n"}},
		{name: "fork", settings: map[string]string{"fork": "true\n"}},
		{name: "review requested changes", settings: map[string]string{"review": "CHANGES_REQUESTED\n"}},
		{name: "wrong base", settings: map[string]string{"base": "release\n"}},
		{name: "red GitHub check", settings: map[string]string{"red": "\n"}},
		{name: "check never started", settings: map[string]string{"nochecks": "\n"}},
		{name: "red main", main: map[string]string{"main-check": "failure\n"}},
		{name: "main check startup failed", main: map[string]string{"main-check": "startup_failure\n"}},
		{name: "unreadable main check", main: map[string]string{"main-fail": "\n"}},
		{name: "Claude cannot start land", env: map[string]string{"CLAUDECODE": "1"}},
		{name: "OpenCode cannot start land", env: map[string]string{"OPENCODE": "1"}},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			number := 50 + i
			f, env, base := newLandFixture(t, number, tc.settings, kit)
			for name, content := range tc.main {
				writeFile(t, f.hub, name, content, 0o644)
			}
			for name, value := range tc.env {
				env[name] = value
			}
			out, code := runLand(t, f, env, number)
			if code == 0 {
				t.Fatalf("unsafe PR passed: %s", out)
			}
			if _, err := os.Stat(filepath.Join(f.hub, strconv.Itoa(number), "merged")); !os.IsNotExist(err) {
				t.Fatalf("unsafe PR was marked merged: %v", err)
			}
			tip := trimLine(string(gitRun(t, f.project, "ls-remote", "origin", "refs/heads/main")))
			if len(tip) < 40 || tip[:40] != trimLine(base) {
				t.Fatalf("unsafe PR moved main from %s to %s", trimLine(base), tip)
			}
		})
	}
}

func TestLandKeepsQueueMovingPastRedAndConflictingPullRequests(t *testing.T) {
	kit := kitBinary(t)
	f := newLandScenarioProject(t, "#!/bin/sh\ntest -f base && ! { [ -f a ] && [ -f b ]; }\n", map[string]string{"base": "1\n"})

	candidates := map[int]map[string]string{
		1: {"a": "1\n"},
		2: {"b": "1\n"},
		3: {"base": "2\n"},
		4: {"base": "3\n"},
		5: {"c": "1\n"},
	}
	for number, edits := range candidates {
		addLandCandidate(t, f, number, edits)
	}
	env := f.baseEnv(map[string]string{
		"CLAUDECODE": "", "CODEX_THREAD_ID": "", "GEMINI_CLI": "", "OPENCODE": "",
		"GH": f.hub, "REMOTE": f.remote, "LAND_CLI": kit, "REQUIRE_APPROVAL": "1", "WAIT": "0", "AGENT": "none",
	})
	out, err := shellEntryPoint(f.project).run(context.Background(), env, "land", "1", "2", "3", "4", "5")
	if code := shellStatus(err); code != 1 {
		t.Fatalf("partly blocked queue exited %d, want 1: %s", code, out)
	}
	if !strings.Contains(string(out), "#2: scripts/check.sh is red") || !strings.Contains(string(out), "#4: conflicts with main in base") {
		t.Fatalf("blocked candidates were not explained: %s", out)
	}
	if !strings.Contains(string(out), "3 merged, 2 left") {
		t.Fatalf("later safe candidates did not get a turn: %s", out)
	}
	for _, number := range []int{1, 3, 5} {
		if _, err := os.Stat(filepath.Join(f.hub, strconv.Itoa(number), "merged")); err != nil {
			t.Fatalf("safe PR %d did not merge: %v", number, err)
		}
	}
	for _, number := range []int{2, 4} {
		if _, err := os.Stat(filepath.Join(f.hub, strconv.Itoa(number), "merged")); !os.IsNotExist(err) {
			t.Fatalf("unsafe PR %d was merged: %v", number, err)
		}
	}
	if got := string(gitRun(t, f.project, "--git-dir", f.remote, "show", "main:base")); got != "2\n" {
		t.Fatalf("main has base %q, want the safe queue result", got)
	}
	for _, path := range []string{"a", "c"} {
		if got := string(gitRun(t, f.project, "--git-dir", f.remote, "show", "main:"+path)); got != "1\n" {
			t.Fatalf("main lost safe change %s: %q", path, got)
		}
	}
	if tree := "\n" + string(gitRun(t, f.project, "--git-dir", f.remote, "ls-tree", "--name-only", "main")) + "\n"; strings.Contains(tree, "\nb\n") {
		t.Fatal("red PR change reached main")
	}
}

func TestLandTimeoutsDoNotBlockLaterPullRequests(t *testing.T) {
	kit := kitBinary(t)
	f := newLandScenarioProject(t, "#!/bin/sh\n[ ! -f hang ] || sleep 1000\ntest -f base\n", map[string]string{"base": "1\n"})
	addLandCandidate(t, f, 17, map[string]string{"hang": "1\n"})
	addLandCandidate(t, f, 18, map[string]string{"b": "1\n"})
	addLandCandidate(t, f, 19, map[string]string{"c": "1\n"})
	writeFile(t, f.hub, "18/slow", "", 0o644)
	env := f.baseEnv(map[string]string{
		"CLAUDECODE": "", "CODEX_THREAD_ID": "", "GEMINI_CLI": "", "OPENCODE": "",
		"GH": f.hub, "REMOTE": f.remote, "LAND_CLI": kit, "REQUIRE_APPROVAL": "1", "WAIT": "0", "AGENT": "none",
		"LIMIT": "2", "CHECKS": "2",
	})
	out, err := shellEntryPoint(f.project).run(context.Background(), env, "land", "17", "18", "19")
	if code := shellStatus(err); code != 1 {
		t.Fatalf("timed-out queue exited %d, want 1: %s", code, out)
	}
	for _, want := range []string{"#17: scripts/check.sh did not finish", "#18: the checks on GitHub did not finish", "1 merged, 2 left"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("timed-out queue lacks %q: %s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(f.hub, "19/merged")); err != nil {
		t.Fatalf("safe PR after timeouts did not merge: %v", err)
	}
	for _, number := range []int{17, 18} {
		if _, err := os.Stat(filepath.Join(f.hub, strconv.Itoa(number), "merged")); !os.IsNotExist(err) {
			t.Fatalf("timed-out PR %d was merged: %v", number, err)
		}
	}
}

func TestLandRefusesChangesToDecisionFiles(t *testing.T) {
	kit := kitBinary(t)
	files := []string{"scripts/check.sh", "AGENTS.md", "docs/CODEOWNERS", "REVIEW.md", "scripts/policy.json", "scripts/render-policy.sh"}
	for i, path := range files {
		t.Run(path, func(t *testing.T) {
			number := 70 + i
			f, env, base := newLandFixture(t, number, map[string]string{"review": "APPROVED\n"}, kit)
			branch := fmt.Sprintf("b%d", number)
			gitRun(t, f.project, "checkout", "-q", branch)
			writeFile(t, f.project, path, "change\n", 0o644)
			gitRun(t, f.project, "add", "-A")
			gitRun(t, f.project, "commit", "-qm", "change decision file")
			gitRun(t, f.project, "push", "-q", "origin", branch)
			gitRun(t, f.project, "checkout", "-q", "main")
			out, code := runLand(t, f, env, number)
			if code != 1 || !strings.Contains(string(out), "changes what decides") || !strings.Contains(string(out), path) {
				t.Fatalf("decision-file edit was not refused: exit=%d output=%s", code, out)
			}
			if _, err := os.Stat(filepath.Join(f.hub, strconv.Itoa(number), "merged")); !os.IsNotExist(err) {
				t.Fatalf("decision-file edit was merged: %v", err)
			}
			if got := trimLine(string(gitRun(t, f.project, "ls-remote", "origin", "refs/heads/main"))); !strings.HasPrefix(got, trimLine(base)) {
				t.Fatalf("refusing decision file moved main from %s to %s", trimLine(base), got)
			}
		})
	}
}

func TestLandRefusesTestMovedToDisabledSuffix(t *testing.T) {
	kit := kitBinary(t)
	f, env, _ := newLandFixture(t, 29, map[string]string{"review": "APPROVED\n"}, kit)
	seedLandAcceptanceTests(t, f, 29)
	before := trimLine(string(gitRun(t, f.project, "ls-remote", "origin", "refs/heads/main")))
	branch := "b29"
	gitRun(t, f.project, "checkout", "-q", branch)
	gitRun(t, f.project, "mv", "tests/one.sh", "tests/one.sh.tmp")
	gitRun(t, f.project, "commit", "-qm", "disable test")
	gitRun(t, f.project, "push", "-q", "origin", branch)
	gitRun(t, f.project, "checkout", "-q", "main")
	out, code := runLand(t, f, env, 29)
	if code != 1 || !strings.Contains(string(out), "takes tests away") || !strings.Contains(string(out), "tests/one.sh") {
		t.Fatalf("disabled test rename was not refused: exit=%d output=%s", code, out)
	}
	if got := trimLine(string(gitRun(t, f.project, "ls-remote", "origin", "refs/heads/main"))); !strings.HasPrefix(got, before) {
		t.Fatalf("refusing disabled test moved main from %s to %s", before, got)
	}
}

func TestLandAllowsTestFilesInOtherLanguages(t *testing.T) {
	kit := kitBinary(t)
	f, env, _ := newLandFixture(t, 31, map[string]string{"review": "APPROVED\n"}, kit)
	gitRun(t, f.project, "checkout", "-q", "b31")
	writeFile(t, f.project, "tests/four.js", "echo four\n", 0o644)
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "add JavaScript test")
	gitRun(t, f.project, "push", "-q", "origin", "b31")
	gitRun(t, f.project, "checkout", "-q", "main")
	if out, code := runLand(t, f, env, 31); code != 0 {
		t.Fatalf("new test in another language was refused: exit=%d output=%s", code, out)
	}
	gitRun(t, f.project, "fetch", "-q", "origin")
	gitRun(t, f.project, "reset", "-q", "--hard", "origin/main")
	gitRun(t, f.project, "checkout", "-qb", "b32", "main")
	writeFile(t, f.project, "q", "other\n", 0o644)
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "other change")
	gitRun(t, f.project, "mv", "tests/four.js", "tests/four.ts")
	gitRun(t, f.project, "commit", "-am", "move test to TypeScript")
	gitRun(t, f.project, "push", "-q", "origin", "b32")
	gitRun(t, f.project, "checkout", "-q", "main")
	writeFile(t, f.hub, "32/branch", "b32\n", 0o644)
	writeFile(t, f.hub, "32/review", "APPROVED\n", 0o644)
	out, code := runLand(t, f, env, 32)
	if code != 0 || !strings.Contains(string(out), "changed existing tests") || !strings.Contains(string(out), "tests/four.ts") {
		t.Fatalf("test language rename was not safely merged and named: exit=%d output=%s", code, out)
	}
}

func addLandCandidate(t *testing.T, f *fixture, number int, edits map[string]string) {
	t.Helper()
	branch := fmt.Sprintf("b%d", number)
	gitRun(t, f.project, "checkout", "-qb", branch, "main")
	for path, content := range edits {
		writeFile(t, f.project, path, content, 0o644)
	}
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "candidate")
	gitRun(t, f.project, "push", "-q", "origin", branch)
	gitRun(t, f.project, "checkout", "-q", "main")
	writeFile(t, f.hub, fmt.Sprintf("%d/branch", number), branch+"\n", 0o644)
	writeFile(t, f.hub, fmt.Sprintf("%d/review", number), "APPROVED\n", 0o644)
}

func seedLandAcceptanceTests(t *testing.T, f *fixture, number int) {
	t.Helper()
	gitRun(t, f.project, "checkout", "-q", "main")
	writeFile(t, f.project, "tests/one.sh", "echo one\n", 0o644)
	writeFile(t, f.project, "tests/two.sh", "echo two\n", 0o644)
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "add tests")
	gitRun(t, f.project, "push", "-q", "origin", "main")
	branch := fmt.Sprintf("b%d", number)
	gitRun(t, f.project, "checkout", "-q", branch)
	gitRun(t, f.project, "merge", "-q", "main")
	gitRun(t, f.project, "push", "-q", "origin", branch)
}

func newLandScenarioProject(t *testing.T, check string, files map[string]string) *fixture {
	t.Helper()
	f := newFixture(t, "main")
	if err := copyTree(filepath.Join(repoRoot(), "scripts"), filepath.Join(f.project, "scripts")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.binDir, "gh", landGH, 0o755)
	writeFile(t, f.project, "scripts/check.sh", check, 0o644)
	for path, content := range files {
		writeFile(t, f.project, path, content, 0o644)
	}
	f.commitAndPush(t, "base")
	return f
}

func TestLandStopsWhenMainMovesDuringChecks(t *testing.T) {
	kit := kitBinary(t)
	f, env, _ := newLandFixture(t, 11, map[string]string{"review": "APPROVED\n"}, kit)
	writeFile(t, f.hub, "11/moves", "", 0o644)
	before := trimLine(string(gitRun(t, f.project, "ls-remote", "origin", "refs/heads/main")))
	out, code := runLand(t, f, env, 11)
	if code != 1 || !strings.Contains(string(out), "#11: main moved in the meantime") {
		t.Fatalf("moving main was not rejected: exit=%d output=%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(f.hub, "11/merged")); !os.IsNotExist(err) {
		t.Fatalf("PR merged after main moved: %v", err)
	}
	after := trimLine(string(gitRun(t, f.project, "ls-remote", "origin", "refs/heads/main")))
	if before == after {
		t.Fatal("fake GitHub check did not move main")
	}
}

func TestLandAllowsCancelledMainCheck(t *testing.T) {
	kit := kitBinary(t)
	f, env, _ := newLandFixture(t, 28, map[string]string{"review": "APPROVED\n"}, kit)
	writeFile(t, f.hub, "main-check", "cancelled\n", 0o644)
	if out, code := runLand(t, f, env, 28); code != 0 {
		t.Fatalf("cancelled main check blocked an approved PR: exit=%d output=%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(f.hub, "28/merged")); err != nil {
		t.Fatalf("approved PR did not merge after cancelled main check: %v", err)
	}
}

func TestLandConflictAgentCannotExpandOrHideItsResolution(t *testing.T) {
	kit := kitBinary(t)
	cases := []struct {
		name       string
		solver     string
		path       string
		wantMerged bool
		wantOutput string
	}{
		{name: "resolved conflict merges", solver: "good", path: "base", wantMerged: true, wantOutput: "the agent solved a conflict"},
		{name: "unresolved conflict stays open", solver: "lazy", path: "base", wantOutput: "could not solve it"},
		{name: "extra edit stays open", solver: "eager", path: "base", wantOutput: "changed more than that: extra"},
		{name: "bad resolution fails checks", solver: "wrong", path: "base", wantOutput: "scripts/check.sh is red"},
		{name: "non-ASCII conflict stays readable", solver: "lazy", path: "café.md", wantOutput: "conflicts with main in café.md"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			number := 20 + i
			f, env := newLandConflictFixture(t, number, kit, tc.path)
			writeFile(t, f.binDir, "solver", `#!/bin/sh
	echo "$1" >"$GH/prompt"
	case "$SOLVER" in
	good) printf 'both\n' >"$CONFLICT_FILE" ;;
	lazy) echo "They contradict each other." ;;
	eager) printf 'both\n' >"$CONFLICT_FILE"; echo x >extra ;;
	wrong) rm "$CONFLICT_FILE" ;;
	*) exit 2 ;;
	esac
	`, 0o755)
			env["AGENT"] = filepath.Join(f.binDir, "solver")
			env["SOLVER"] = tc.solver
			env["CONFLICT_FILE"] = tc.path
			out, code := runLand(t, f, env, number)
			merged := code == 0
			if merged != tc.wantMerged || !strings.Contains(string(out), tc.wantOutput) {
				t.Fatalf("conflict policy mismatch: exit=%d output=%s", code, out)
			}
			if _, err := os.Stat(filepath.Join(f.hub, strconv.Itoa(number), "merged")); merged != (err == nil) {
				t.Fatalf("merge marker disagrees with result: merged=%v err=%v", merged, err)
			}
			wantMain := "main\n"
			if tc.wantMerged {
				wantMain = "both\n"
			}
			if got := string(gitRun(t, f.project, "--git-dir", f.remote, "show", "main:"+tc.path)); got != wantMain {
				t.Fatalf("main conflict file is %q, want %q", got, wantMain)
			}
			prompt, err := os.ReadFile(filepath.Join(f.hub, "prompt"))
			if err != nil || !strings.Contains(string(prompt), "conflict markers in: "+tc.path) {
				t.Fatalf("agent did not receive the conflict path: %q err=%v", prompt, err)
			}
		})
	}
}

func newLandConflictFixture(t *testing.T, number int, kit, path string) (*fixture, map[string]string) {
	t.Helper()
	f, env, _ := newLandFixture(t, number, nil, kit)
	writeFile(t, f.project, "scripts/check.sh", fmt.Sprintf("#!/bin/sh\ntest -f '%s'\n", path), 0o755)
	writeFile(t, f.project, path, "main\n", 0o644)
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "main conflict")
	gitRun(t, f.project, "push", "-q", "origin", "main")
	branch := fmt.Sprintf("b%d", number)
	gitRun(t, f.project, "checkout", "-q", branch)
	writeFile(t, f.project, path, "candidate\n", 0o644)
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "candidate conflict")
	gitRun(t, f.project, "push", "-q", "origin", branch)
	gitRun(t, f.project, "checkout", "-q", "main")
	writeFile(t, f.hub, fmt.Sprintf("%d/review", number), "APPROVED\n", 0o644)
	return f, env
}

func newLandFixture(t *testing.T, number int, settings map[string]string, kit string) (*fixture, map[string]string, string) {
	t.Helper()
	f := newFixture(t, "main")
	if err := copyTree(filepath.Join(repoRoot(), "scripts"), filepath.Join(f.project, "scripts")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.binDir, "gh", landGH, 0o755)
	f.addProjectFile(t, "scripts/check.sh", "#!/bin/sh\necho ok\n")
	f.commitAndPush(t, "base")
	gitRun(t, f.project, "remote", "set-head", "origin", "-a")
	base := trimLine(string(gitRun(t, f.project, "rev-parse", "HEAD")))
	branch := fmt.Sprintf("b%d", number)
	gitRun(t, f.project, "checkout", "-qb", branch)
	f.addProjectFile(t, "candidate.txt", "candidate\n")
	gitRun(t, f.project, "add", "-A")
	gitRun(t, f.project, "commit", "-qm", "candidate")
	gitRun(t, f.project, "push", "-q", "origin", branch)
	gitRun(t, f.project, "checkout", "-q", "main")
	writeFile(t, f.hub, fmt.Sprintf("%d/branch", number), branch+"\n", 0o644)
	for name, content := range settings {
		writeFile(t, f.hub, fmt.Sprintf("%d/%s", number, name), content, 0o644)
	}
	env := f.baseEnv(map[string]string{
		"CLAUDECODE":       "",
		"CODEX_THREAD_ID":  "",
		"GEMINI_CLI":       "",
		"OPENCODE":         "",
		"GH":               f.hub,
		"REMOTE":           f.remote,
		"LAND_CLI":         kit,
		"REQUIRE_APPROVAL": "1",
		"WAIT":             "0",
		"AGENT":            "none",
	})
	return f, env, base
}

func runLand(t *testing.T, f *fixture, env map[string]string, number int) ([]byte, int) {
	t.Helper()
	out, err := shellEntryPoint(f.project).run(context.Background(), env, "land", strconv.Itoa(number))
	return out, shellStatus(err)
}

func trimLine(value string) string {
	return strings.TrimSpace(value)
}

func countWorktrees(data string) int {
	return strings.Count(data, "worktree ")
}

const landGH = `#!/bin/sh
d=$GH/$3
case "$1 $2" in
"repo view") echo main ;;
"api repos/"*check-runs*) [ ! -f "$GH/main-fail" ] || exit 1; cat "$GH/main-check" 2>/dev/null || echo success ;;
"pr view")
  branch=$(cat "$d/branch"); sha=$(git -C "$REMOTE" rev-parse "$branch")
  case "$*" in
  *--json\ number,url,state,*)
    [ ! -f "$d/stale" ] || sha=$(git -C "$REMOTE" rev-parse main)
    st=$(cat "$d/state" 2>/dev/null || echo OPEN)
    dr=$(cat "$d/draft" 2>/dev/null || echo false)
    fk=$(cat "$d/fork" 2>/dev/null || echo false)
    rv=$(cat "$d/review" 2>/dev/null || echo "")
    bs=$(cat "$d/base" 2>/dev/null || echo main)
    cc=SUCCESS; [ ! -f "$d/red" ] || cc=FAILURE
    printf '{"number":%s,"url":"https://github.com/o/r/pull/%s","state":"%s","isDraft":%s,"isCrossRepository":%s,"reviewDecision":"%s","baseRefName":"%s","headRefName":"%s","headRefOid":"%s","statusCheckRollup":[{"name":"check","status":"COMPLETED","conclusion":"%s"}]}\n' "$3" "$3" "$st" "$dr" "$fk" "$rv" "$bs" "$branch" "$sha" "$cc" ;;
  *statusCheckRollup*) [ -f "$d/nochecks" ] && echo 0 || echo 1 ;;
  *) printf '%s\n' "$(cat "$d/state" 2>/dev/null || echo OPEN)" "$(cat "$d/draft" 2>/dev/null || echo false)" "$(cat "$d/fork" 2>/dev/null || echo false)" "$(cat "$d/review" 2>/dev/null || echo NONE)" "$(cat "$d/base" 2>/dev/null || echo main)" "$branch" "$sha" ;;
  esac ;;
"pr checks")
  [ ! -f "$d/moves" ] || git -C "$REMOTE" update-ref refs/heads/main "$(git -C "$REMOTE" commit-tree -p main -m moved 'main^{tree}')"
  [ ! -f "$d/slow" ] || sleep 1000
  [ ! -f "$d/red" ] ;;
"pr merge")
  : >"$d/attempted"
  sha=$(git -C "$REMOTE" rev-parse "$(cat "$d/branch")")
  [ "$6" = "$sha" ] || exit 1
  git -C "$REMOTE" update-ref refs/heads/main "$sha"; echo "$4" >"$d/merged" ;;
*) exit 1 ;;
esac
`
