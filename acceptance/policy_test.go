package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowPolicyContract(t *testing.T) {
	workflow := readRepoFile(t, ".github/workflows/check.yml")
	for _, line := range []string{
		"  pull_request:",
		"  push:",
		"    branches: [main]",
		"concurrency:",
		"  group: ${{ github.workflow }}-${{ github.ref }}",
		"  cancel-in-progress: true",
		"  check:",
		"      - name: Prepare check timings",
		"        run: mkdir -p \"$RUNNER_TEMP/leftlane-check-timings\"",
		"          LEFTLANE_TIMINGS: ${{ runner.temp }}/leftlane-check-timings",
		"        run: sh scripts/check.sh",
		"      - name: Summarize check timings",
		"      - name: Upload check timings",
		"        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2",
		"          if-no-files-found: warn",
		"          retention-days: 7",
		"            ${{ runner.temp }}/leftlane-check-timings/steps.tsv",
		"            ${{ runner.temp }}/leftlane-check-timings/suites.tsv",
		"      - uses: actions/cache@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0",
		"          path: ~/.cache/go-build",
	} {
		requireLine(t, workflow, line)
	}
	requireCount(t, workflow, "        if: always()", 2)
	requireCount(t, workflow, "        continue-on-error: true", 2)
	if !strings.Contains(workflow, "head -n 5") {
		t.Fatal("check summary does not list the five slowest suites")
	}
	if strings.Contains(workflow, "\n      types:") || strings.Contains(workflow, "\n      paths:") {
		t.Fatal("check workflow has an event filter")
	}

	agents := readRepoFile(t, ".github/workflows/agents.yml")
	requireLine(t, agents, "      - uses: DeterminateSystems/nix-installer-action@3138316df39ed29be04236d7ffc686fa525866aa # v23")
	requireCount(t, agents, "develop .#${{ matrix.client }} --command sh -c", 1)
	requireLine(t, agents, "        client: [claude, codex, gemini, grok, opencode]")
	requireLine(t, agents, "          VERSION: ${{ steps.clients.outputs.version }}")
	requireLine(t, agents, "        name: summary")
	requireLine(t, readRepoFile(t, ".github/workflows/languages.yml"), "        name: summary")
	requireLine(t, agents, "          summarize: false")
	if strings.Contains(agents, "npm install") || strings.Contains(workflow, "npm install") {
		t.Fatal("a workflow installs dependencies with npm")
	}
	if strings.Contains(agents, "\n      packaged:") {
		t.Fatal("agent hooks are a separate matrix dimension")
	}
	requireCount(t, agents, "              status=1", 2)
	for _, mode := range []string{"0", "1"} {
		requireLine(t, agents, "            if AGENTS_ONLY=${{ matrix.client }} PACKAGED_HOOKS="+mode+" STRICT=1 sh tests/agents.test.sh; then")
	}
	if !strings.Contains(agents, "version=%s\\n") {
		t.Fatal("agent workflow does not publish the client version")
	}
}

func TestCLIRequiresCommittedSettings(t *testing.T) {
	f := newFixture(t, "main")
	config := `{
  "files": ["leftlane.json"],
  "directories": ["internal"],
  "tests": "*.test.sh",
  "key": "leftlane",
  "deny": ["forbidden"],
  "seconds": {"suite": 1, "stop": 2, "hook": 3, "check": 1, "agent": 1, "checks": 1, "ci": 60},
  "check": ["true"],
  "try": ["true"]
}
`
	writeFile(t, f.project, "leftlane.json", config, 0o644)
	entry := binaryEntryPoint(f.project, kitBinary(t))
	out, err := entry.run(context.Background(), f.baseEnv(nil), "stop")
	if shellStatus(err) != 1 || !strings.Contains(string(out), "leftlane.json is not tracked") {
		t.Fatalf("untracked settings returned status %d and output %q", shellStatus(err), out)
	}
	gitRun(t, f.project, "add", "leftlane.json")
	gitRun(t, f.project, "commit", "-qm", "add settings")
	if out, err := entry.run(context.Background(), f.baseEnv(nil), "stop"); err != nil {
		t.Fatalf("committed settings: %v\n%s", err, out)
	}
	writeFile(t, f.project, "leftlane.json", config+"\n", 0o644)
	out, err = entry.run(context.Background(), f.baseEnv(nil), "stop")
	if shellStatus(err) != 1 || !strings.Contains(string(out), "leftlane.json differs from the committed version") {
		t.Fatalf("changed settings returned status %d and output %q", shellStatus(err), out)
	}
}

func readRepoFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func copyFile(t *testing.T, source, destination string) {
	t.Helper()
	info, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, data, info.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
}

func requireLine(t *testing.T, contents, line string) {
	t.Helper()
	for _, current := range strings.Split(contents, "\n") {
		if current == line {
			return
		}
	}
	t.Errorf("missing required line %q", line)
}

func requireCount(t *testing.T, contents, line string, want int) {
	t.Helper()
	if got := strings.Count(contents, line); got != want {
		t.Errorf("line %q occurs %d times, want %d", line, got, want)
	}
}
