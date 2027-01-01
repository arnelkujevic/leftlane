package acceptance

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
	if got, code := runAgentCommand(script, bin, ""); code != 0 || got != "claude|-p|--permission-mode|auto|fix it\n" {
		t.Fatalf("claude preference output=%q exit=%d", got, code)
	}
	if err := os.Remove(filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	if got, code := runAgentCommand(script, bin, ""); code != 0 || got != "codex|exec|-s|workspace-write|fix it\n" {
		t.Fatalf("codex fallback output=%q exit=%d", got, code)
	}
	if err := os.Remove(filepath.Join(bin, "codex")); err != nil {
		t.Fatal(err)
	}
	if got, code := runAgentCommand(script, bin, ""); code != 0 || got != "gemini|--sandbox|--approval-mode|yolo|-p|fix it\n" {
		t.Fatalf("gemini fallback output=%q exit=%d", got, code)
	}
	if got, code := runAgentCommand(script, bin, "custom --flag"); code != 0 || got != "custom|--flag|fix it\n" {
		t.Fatalf("AGENT override output=%q exit=%d", got, code)
	}
	if err := os.Remove(filepath.Join(bin, "gemini")); err != nil {
		t.Fatal(err)
	}
	if got, code := runAgentCommand(script, bin, ""); code != 127 || !strings.Contains(got, "no agent found") {
		t.Fatalf("missing agent output=%q exit=%d", got, code)
	}
}

func agentCommandStub(name string) string {
	return "#!/bin/sh\nprintf '%s' '" + name + "'\nfor a in \"$@\"; do printf '|%s' \"$a\"; done\nprintf '\\n'\n"
}

func runAgentCommand(script, bin, agent string) (string, int) {
	cmd := exec.Command("/bin/sh", script, "fix it")
	cmd.Env = []string{"PATH=" + bin}
	if agent != "" {
		cmd.Env = append(cmd.Env, "AGENT="+agent)
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return string(out), exit.ExitCode()
	}
	return string(out), 1
}
