package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

func TestUpkeepRejectsInvalidAgentBudgetsBeforeWriter(t *testing.T) {
	for _, budget := range []string{"0", "-1", "1.5", "ten", "5 5", "9999999999"} {
		t.Run(budget, func(t *testing.T) {
			f := newTicketFixture(t)
			out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
				"AGENT_BUDGET_SECONDS": budget,
				"DO":                   `echo should-not-run >result`,
			}), "upkeep", "ticket", "1")
			if shellStatus(err) != 2 || !strings.Contains(string(out), "whole number of seconds") {
				t.Fatalf("invalid budget %q exited %d: %s", budget, shellStatus(err), out)
			}
			if lineCount(t, filepath.Join(f.hub, "writer-calls")) != 0 || fileExists(filepath.Join(f.hub, "created")) {
				t.Fatal("invalid budget started an agent or published a draft")
			}
		})
	}
}

func TestUpkeepAgentBudgetReachesWriter(t *testing.T) {
	f := newTicketFixture(t)
	out, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(map[string]string{
		"AGENT_BUDGET_SECONDS": "30",
		"DO":                   `echo result >result; echo Done`,
	}), "upkeep", "ticket", "1")
	if err != nil {
		t.Fatalf("valid budget run exited %d: %s", shellStatus(err), out)
	}
	prompt, readErr := os.ReadFile(filepath.Join(f.hub, "prompt"))
	if readErr != nil || !strings.Contains(string(prompt), "You have 30 seconds") {
		t.Fatalf("writer did not receive remaining budget: %q err=%v", prompt, readErr)
	}
}

func TestAgentCommandPreferenceFallbackAndOverride(t *testing.T) {
	bin := t.TempDir()
	if err := os.Symlink("/bin/sh", filepath.Join(bin, "sh")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claude", "codex", "gemini", "custom"} {
		writeFile(t, bin, name, agentCommandStub(name), 0o755)
	}
	script := filepath.Join(repoRoot(), "scripts", "agent")
	assertAgentCommand(t, script, bin, "", "claude|-p|--permission-mode|auto|fix it\n", 0)
	removeAgentCommand(t, bin, "claude")
	assertAgentCommand(t, script, bin, "", "codex|exec|-s|workspace-write|fix it\n", 0)
	removeAgentCommand(t, bin, "codex")
	assertAgentCommand(t, script, bin, "", "gemini|--sandbox|--approval-mode|yolo|-p|fix it\n", 0)
	assertAgentCommand(t, script, bin, "custom --flag", "custom|--flag|fix it\n", 0)
	removeAgentCommand(t, bin, "gemini")
	assertAgentCommand(t, script, bin, "", "no agent found", 127)
}

func assertAgentCommand(t *testing.T, script, bin, agent, expected string, expectedCode int) {
	t.Helper()
	got, code := runAgentCommand(script, bin, agent)
	if code != expectedCode || !strings.Contains(got, expected) {
		t.Fatalf("agent=%q output=%q exit=%d, want exit=%d and %q", agent, got, code, expectedCode, expected)
	}
}

func removeAgentCommand(t *testing.T, bin, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(bin, name)); err != nil {
		t.Fatal(err)
	}
}

func agentCommandStub(name string) string {
	return "#!/bin/sh\nprintf '%s' '" + name + "'\nfor a in \"$@\"; do printf '|%s' \"$a\"; done\nprintf '\\n'\n"
}

func runAgentCommand(script, bin, agent string) (string, int) {
	cmd := proc.Command("/bin/sh", script, "fix it")
	cmd.Env = []string{"PATH=" + bin}
	if agent != "" {
		cmd.Env = append(cmd.Env, "AGENT="+agent)
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	if cmd.ProcessState != nil {
		return string(out), cmd.ProcessState.ExitCode()
	}
	return string(out), 1
}
