package acceptance

import (
	"encoding/json"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckAcceptanceNamesBrokenLinkAndKey(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	writeFile(t, f.project, "doc.md", "[bad](missing.md)\n", 0o644)
	writeFile(t, f.project, "token.txt", "ghp_"+strings.Repeat("0", 20)+"\n", 0o644)
	gitRun(t, f.project, "add", "-A")

	output, err := entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) == 0 {
		t.Fatalf("check accepted a broken link and key: %s", output)
	}
	for _, path := range []string{"doc.md", "token.txt"} {
		if !strings.Contains(string(output), path) {
			t.Errorf("check output omitted %q: %s", path, output)
		}
	}
	if got := strings.Count(string(output), "Fix:"); got < 2 {
		t.Fatalf("check output has %d Fix hints, want one for links and one for keys: %s", got, output)
	}
	if err := os.Remove(filepath.Join(f.project, "doc.md")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.project, "token.txt", "a private key name in program text\n", 0o644)
	gitRun(t, f.project, "add", "-A")
	output, err = entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) != 0 {
		t.Fatalf("check rejected program text without key material: %v\n%s", err, output)
	}
}

func TestCheckAcceptanceResolvesAgentLinks(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	writeFile(t, f.project, "present.md", "present\n", 0o644)
	writeFile(t, f.project, ".agents/note.md", "[sibling](sibling.md)\n", 0o644)
	writeFile(t, f.project, ".agents/sibling.md", "sibling\n", 0o644)
	writeFile(t, f.project, ".agents/note2.md", "[root](present.md)\n", 0o644)
	gitRun(t, f.project, "add", "-A")

	output, err := entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) != 0 {
		t.Fatalf("check rejected valid root and .agents links: %v\n%s", err, output)
	}
	writeFile(t, f.project, ".agents/note.md", "[bad](missing.md)\n", 0o644)
	output, err = entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) == 0 || !strings.Contains(string(output), ".agents/note.md: missing.md does not exist") {
		t.Fatalf("check result for broken .agents link = %v, %s", err, output)
	}
}

func newCheckAcceptanceFixture(t *testing.T) (*fixture, entryPoint) {
	t.Helper()
	f := newFixture(t, "main")
	for _, name := range []string{"check.sh", "limit"} {
		source := filepath.Join(repoRoot(), "scripts", name)
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, f.project, filepath.Join("scripts", name), string(data), 0o755)
	}
	copyFile(t, filepath.Join(repoRoot(), ".githooks", "pre-push"), filepath.Join(f.project, ".githooks", "pre-push"))
	writeFile(t, f.project, "scripts/agent", "#!/bin/sh\n", 0o755)
	for _, name := range []string{"verify", "land", "stop", "upkeep", "policy"} {
		writeFile(t, f.project, filepath.Join("tests", name+".test.sh"), "#!/bin/sh\necho ok\n", 0o755)
	}
	return f, shellEntryPoint(f.project)
}


func TestCheckAcceptanceDetectsSupportedKeyFormats(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	cases := []struct {
		name    string
		content string
	}{
		{name: "project token", content: "sk-proj-" + strings.Repeat("0", 20) + "\n"},
		{name: "bot token", content: "xoxb-" + strings.Repeat("0", 20) + "\n"},
		{name: "user token", content: "xoxp-" + strings.Repeat("0", 20) + "\n"},
		{name: "GitHub token", content: "ghp_" + strings.Repeat("0", 20) + "\n"},
		{name: "GitHub OAuth token", content: "gho_" + strings.Repeat("0", 20) + "\n"},
		{name: "binary token", content: "a\x00b\n" + "ghp_" + strings.Repeat("0", 20)},
		{name: "private key", content: strings.Join([]string{"-----BEGIN", "PRIVATE", "KEY-----\nMIIE"}, " ")},
		{name: "private key with escaped body", content: strings.Join([]string{"-----BEGIN", "PRIVATE", "KEY-----"}, " ") + `\nMIIE`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, f.project, "token.txt", tc.content, 0o644)
			gitRun(t, f.project, "add", "token.txt")
			output, err := entry.run(context.Background(), f.baseEnv(nil), "check")
			if shellStatus(err) == 0 || !strings.Contains(string(output), "token.txt") {
				t.Fatalf("check result for %s = %v, %s; want token.txt rejection", tc.name, err, output)
			}
		})
	}
}

func TestCheckAcceptanceTimingsLeaveOutputUnchangedAndAvoidProbeLeak(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	plain, err := entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) != 0 {
		t.Fatalf("plain check = %v, %s", err, plain)
	}
	timings := filepath.Join(f.root, "timings")
	if err := os.MkdirAll(timings, 0o700); err != nil {
		t.Fatal(err)
	}
	probe := "acceptance-probe-must-not-leak"
	timed, err := entry.run(context.Background(), f.baseEnv(map[string]string{
		"LEFTLANE_TIMINGS": timings,
		"SECRET_PROBE":     probe,
	}), "check")
	if shellStatus(err) != 0 || string(plain) != string(timed) {
		t.Fatalf("timed check changed output or failed: plain=%q timed=%q err=%v", plain, timed, err)
	}
	for _, name := range []string{"steps.tsv", "suites.tsv"} {
		data, err := os.ReadFile(filepath.Join(timings, name))
		if err != nil {
			t.Fatal(err)
		}
		if len(data) == 0 || strings.Contains(string(data), probe) {
			t.Errorf("%s is empty or contains the environment probe", name)
		}
	}
	suites, err := os.ReadFile(filepath.Join(timings, "suites.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(suites), "verify\t") {
		t.Fatalf("suite timing did not record verify: %s", suites)
	}
}


func TestCheckAcceptanceRejectsPortableTemplateAndExternalReferenceViolations(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	writeFile(t, f.project, "scripts/agent", "#!/bin/sh\nsed -i \"s/a/b/\" f\n", 0o755)
	writeFile(t, f.project, "tests/isolation-runner", "#!/bin/sh\nsed -i \"s/a/b/\" f\n", 0o755)
	writeFile(t, f.project, ".agents/note.md", "leftlane leak\n", 0o644)
	writeFile(t, f.project, "AGENTS.md", "See https://example.com/tool\n", 0o644)
	gitRun(t, f.project, "add", "-A")

	output, err := entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) == 0 {
		t.Fatalf("check accepted portable, template, or external-reference violations: %s", output)
	}
	for _, issue := range []string{"scripts/agent", "tests/isolation-runner", ".agents/note.md", "https://example.com/tool"} {
		if !strings.Contains(string(output), issue) {
			t.Errorf("check output omitted %q: %s", issue, output)
		}
	}
}


func TestCheckAcceptanceReportsFailedAndMissingSuitesButSkipsAgents(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	writeFile(t, f.project, "tests/land.test.sh", "#!/bin/sh\nexit 1\n", 0o755)
	writeFile(t, f.project, "tests/upkeep.test.sh", "#!/bin/sh\necho nothing\n", 0o755)
	writeFile(t, f.project, "tests/policy.test.sh", "#!/bin/sh\nexit 124\n", 0o755)
	writeFile(t, f.project, "tests/one-more.test.sh", "#!/bin/sh\nexit 1\n", 0o755)
	writeFile(t, f.project, "tests/agents.test.sh", "#!/bin/sh\nexit 1\n", 0o755)
	if err := os.Remove(filepath.Join(f.project, "tests/verify.test.sh")); err != nil {
		t.Fatal(err)
	}
	gitRun(t, f.project, "add", "-A")

	output, err := entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) == 0 {
		t.Fatalf("check accepted missing and failing suites: %s", output)
	}
	for _, want := range []string{
		"land.test.sh is red", "upkeep.test.sh is red", "policy.test.sh is red",
		"one-more.test.sh is red", "verify.test.sh is red",
	} {
		if !strings.Contains(string(output), want) {
			t.Errorf("check output omitted %q: %s", want, output)
		}
	}
	if strings.Contains(string(output), "agents.test.sh") {
		t.Fatalf("check unexpectedly ran the agent-client suite: %s", output)
	}
}

func TestCheckAcceptanceRecordsRedAndExit124ChildrenInTimings(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	writeFile(t, f.project, "tests/land.test.sh", "#!/bin/sh\nexit 1\n", 0o755)
	writeFile(t, f.project, "tests/upkeep.test.sh", "#!/bin/sh\necho nothing\n", 0o755)
	writeFile(t, f.project, "tests/policy.test.sh", "#!/bin/sh\nexit 124\n", 0o755)
	gitRun(t, f.project, "add", "-A")
	timings := filepath.Join(f.root, "timings")
	if err := os.MkdirAll(timings, 0o700); err != nil {
		t.Fatal(err)
	}

	output, err := entry.run(context.Background(), f.baseEnv(map[string]string{"LEFTLANE_TIMINGS": timings}), "check")
	if shellStatus(err) == 0 {
		t.Fatalf("check accepted red suites while recording timings: %s", output)
	}
	data, err := os.ReadFile(filepath.Join(timings, "suites.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][3]string{
		"land":   {"1", "0", "1"},
		"upkeep": {"0", "0", "1"},
		"policy": {"124", "0", "1"},
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 7 {
			continue
		}
		values, ok := want[fields[0]]
		if !ok {
			continue
		}
		if fields[4] != values[0] || fields[5] != values[1] || fields[6] != values[2] {
			t.Errorf("%s timing = %v, want exit/timeout/failed %v", fields[0], fields[4:7], values)
		}
		delete(want, fields[0])
	}
	if len(want) != 0 {
		t.Fatalf("missing suite timing rows: %v\n%s", want, data)
	}
}

func TestCheckAcceptancePreservesPermissionParity(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	writeFile(t, f.project, ".claude/settings.json", "{\"permissions\":{\"deny\":[\"Bash(git clean *)\"]}}\n", 0o644)
	writeFile(t, f.project, "opencode.json", "{\"permission\":{\"bash\":{\"git clean *\":\"deny\",\"git -C * clean *\":\"deny\",\"git reset --hard\":\"deny\"}}}\n", 0o644)

	output, err := entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) != 0 {
		t.Fatalf("check rejected matching denies with an extra OpenCode restriction: %v\n%s", err, output)
	}

	writeFile(t, f.project, ".claude/settings.json", "{\"permissions\":{}}\n", 0o644)
	output, err = entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) == 0 || !strings.Contains(string(output), "Fix: check .claude/settings.json") {
		t.Fatalf("check accepted a missing Claude deny list: %v\n%s", err, output)
	}
}

func TestCheckAcceptanceIgnoresBinaryPrivateKeyMarker(t *testing.T) {
	f, entry := newCheckAcceptanceFixture(t)
	header := strings.Join([]string{"-----BEGIN", "PRIVATE", "KEY-----"}, " ")
	writeFile(t, f.project, "token.bin", string(append([]byte(header), 0, '0', 'x')), 0o644)
	gitRun(t, f.project, "add", "token.bin")

	output, err := entry.run(context.Background(), f.baseEnv(nil), "check")
	if shellStatus(err) != 0 || strings.Contains(string(output), "token.bin") {
		t.Fatalf("check rejected a binary PEM-like marker: %v\n%s", err, output)
	}
}

func TestCheckAcceptanceKeepsClaudeDangerousGitDenies(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(), ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}

	denied := make(map[string]bool, len(settings.Permissions.Deny))
	for _, rule := range settings.Permissions.Deny {
		denied[rule] = true
	}
	commands := []string{"git", "git -C *"}
	operations := []string{"clean *", "checkout -- .", "restore .", "stash drop *", "stash clear*"}
	for _, command := range commands {
		for _, operation := range operations {
			rule := "Bash(" + command + " " + operation + ")"
			if !denied[rule] {
				t.Errorf("Claude settings do not deny %q", rule)
			}
		}
	}
}
