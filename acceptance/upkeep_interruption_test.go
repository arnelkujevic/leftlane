//go:build unix

package acceptance

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/publication"
)

func TestUpkeepSIGKILLRecoveryAtEveryEffect(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	binary := kitBinary(t)
	for _, stage := range []string{"writer", "commit", "check", "review", "push", "pr"} {
		t.Run(stage, func(t *testing.T) {
			runSIGKILLRecoveryCase(t, stage, binary, realGit)
		})
	}
}

func runSIGKILLRecoveryCase(t *testing.T, stage, binary, realGit string) {
	t.Helper()
	f := newFixture(t, "main")
	if err := copyTree(filepath.Join(repoRoot(), ".agents"), filepath.Join(f.project, ".agents")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.project, "scripts/check.sh", "#!/bin/sh\n"+killStageScript()+"\nprintf '%s\\n' checked >> \"$HUB/effects\"\nkill_stage check\n", 0o755)
	writeFile(t, f.project, "scripts/try.sh", "#!/bin/sh\n"+killStageScript()+"\nprintf '%s\\n' tried >> \"$HUB/effects\"\nkill_stage check\n", 0o755)
	f.commitAndPush(t, "base")
	gitRun(t, f.project, "remote", "set-head", "origin", "-a")

	writeFile(t, f.binDir, "agent", "#!/bin/sh\n"+killStageScript()+"\nprintf '%s\\n' 'candidate survives' > retained.txt\nprintf '%s\\n' writer >> \"$HUB/effects\"\nkill_stage writer\nprintf '%s\\n' 'Summary: preserve accepted edit'\n", 0o755)
	writeFile(t, f.binDir, "reviewer", "#!/bin/sh\n"+killStageScript()+"\nprintf '%s\\n' review >> \"$HUB/effects\"\nkill_stage review\nprintf '%s' '{\"findings\":[]}'\n", 0o755)
	writeFile(t, f.binDir, "git", "#!/bin/sh\n"+killStageScript()+"\n\"$REAL_GIT\" \"$@\"\nstatus=$?\n[ \"$status\" -eq 0 ] || exit \"$status\"\ncase \"$1\" in\ncommit) kill_stage commit ;;\npush) kill_stage push ;;\nesac\nexit \"$status\"\n", 0o755)
	writeFile(t, f.binDir, "gh", "#!/bin/sh\n"+killStageScript()+"\nif [ \"$1\" = issue ] && [ \"$2\" = view ]; then\n  printf '%s\\n' '{\"title\":\"Keep edit\",\"body\":\"\"}'\nelif [ \"$1\" = api ]; then\n  if [ -f \"$HUB/pr-sha\" ]; then\n    sha=$(cat \"$HUB/pr-sha\")\n    printf '[{\"number\":93,\"state\":\"open\",\"head\":{\"ref\":\"ticket/42\",\"sha\":\"%s\",\"repo\":{\"id\":1}},\"base\":{\"repo\":{\"id\":1}}}]' \"$sha\"\n  else\n    printf '[]'\n  fi\nelif [ \"$1\" = pr ] && [ \"$2\" = create ]; then\n  printf '%s\\n' created >> \"$GH_CREATE_LOG\"\n  \"$REAL_GIT\" rev-parse HEAD > \"$HUB/pr-sha\"\n  kill_stage pr\n  printf '%s\\n' 'https://github.com/acceptance/leftlane/pull/93'\nelse\n  printf 'unexpected gh call: %s\\n' \"$*\" >&2\n  exit 1\nfi\n", 0o755)

	entry := binaryEntryPoint(f.project, binary)
	pidFile := filepath.Join(f.hub, "binary.pid")
	env := func(stage string) map[string]string {
		return f.baseEnv(map[string]string{
			"AGENT":               filepath.Join(f.binDir, "agent"),
			"REVIEW_AGENT":        filepath.Join(f.binDir, "reviewer"),
			"REAL_GIT":            realGit,
			"HUB":                 f.hub,
			"GH_CREATE_LOG":       filepath.Join(f.hub, "created.log"),
			"UPKEEP_KILL_STAGE":   stage,
			"UPKEEP_PID_FILE":     pidFile,
			"AGENT_BUDGET_SECONDS": "60",
		})
	}
	output, err := runUpkeepBinary(entry, env(stage), pidFile)
	exit, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("stage %s did not kill the binary: err=%v output=%s", stage, err, output)
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Fatalf("stage %s exit = %v, want SIGKILL; output=%s", stage, exit, output)
	}

	output, err = runUpkeepBinary(entry, env(""), pidFile)
	if err != nil {
		t.Fatalf("resume after %s: %v\n%s", stage, err, output)
	}
	if got := strings.TrimSpace(string(gitRun(t, f.root, "--git-dir="+f.remote, "show", "refs/heads/ticket/42:retained.txt"))); got != "candidate survives" {
		t.Fatalf("resume after %s lost edit: %q", stage, got)
	}
	created, err := os.ReadFile(filepath.Join(f.hub, "created.log"))
	if err != nil || len(strings.Fields(string(created))) != 1 {
		t.Fatalf("resume after %s created %q PRs: log=%q err=%v", stage, strings.Fields(string(created)), created, err)
	}
	assertWriterRunCount(t, f.hub, stage)
	lockPath := filepath.Join(f.project, ".git", "upkeep-run.lock")
	assertLockReleased(t, lockPath, stage)
}

func runUpkeepBinary(entry entryPoint, env map[string]string, pidFile string) (string, error) {
	cmd := entry.command(context.Background(), "upkeep", "ticket", "42")
	cmd.Dir = entry.root
	cmd.Env = mergedEnv(os.Environ(), env)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		return output.String(), err
	}
	if err := os.WriteFile(pidFile, []byte(fmt.Sprint(cmd.Process.Pid)), 0o600); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return output.String(), err
	}
	err := cmd.Wait()
	return output.String(), err
}

func killStageScript() string {
	return "kill_stage() {\n" +
		"  [ \"$UPKEEP_KILL_STAGE\" = \"$1\" ] || return 0\n" +
		"  while [ ! -s \"$UPKEEP_PID_FILE\" ]; do sleep 0.01; done\n" +
		"  kill -KILL \"$(cat \"$UPKEEP_PID_FILE\")\"\n" +
		"}\n"
}
func assertWriterRunCount(t *testing.T, hub, stage string) {
	t.Helper()
	effects, err := os.ReadFile(filepath.Join(hub, "effects"))
	if err != nil {
		t.Fatal(err)
	}
	want := 1
	if stage == "writer" {
		want = 2
	}
	if got := strings.Count(string(effects), "writer\n"); got != want {
		t.Fatalf("resume after %s ran writer %d times, want %d", stage, got, want)
	}
}
func assertLockReleased(t *testing.T, path, stage string) {
	t.Helper()
	lock, err := publication.AcquireTicketLock(path)
	if err != nil {
		t.Fatalf("resume after %s left lock held: %v", stage, err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != 0 {
		t.Fatalf("lock file after %s = size %v, err=%v", stage, info, err)
	}
}

