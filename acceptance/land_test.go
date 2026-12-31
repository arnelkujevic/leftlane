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
"pr checks") [ ! -f "$d/red" ] ;;
"pr merge")
  sha=$(git -C "$REMOTE" rev-parse "$(cat "$d/branch")")
  [ "$6" = "$sha" ] || exit 1
  git -C "$REMOTE" update-ref refs/heads/main "$sha"; echo "$4" >"$d/merged" ;;
*) exit 1 ;;
esac
`
