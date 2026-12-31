package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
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

func TestPolicyEntrypointsAndPlantedFaults(t *testing.T) {
	if out, err := proc.Command("sh", filepath.Join(repoRoot(), "scripts/render-policy.sh"), "--check").CombinedOutput(); err != nil {
		t.Fatalf("render policy check: %v\n%s", err, out)
	}
	kit := kitBinary(t)
	if out, err := binaryEntryPoint(repoRoot(), kit).run(context.Background(), nil, "policy", "--check"); err != nil {
		t.Fatalf("CLI policy check: %v\n%s", err, out)
	}

	root := t.TempDir()
	copyFile(t, kit, filepath.Join(root, "leftlane"))
	for _, name := range []string{
		"scripts/check.sh", "scripts/stop.sh", "scripts/upkeep.sh", "scripts/land.sh", "scripts/policy.json",
		".githooks/pre-push", ".github/workflows/check.yml", ".claude/settings.json", ".codex/hooks.json",
		".gemini/settings.json", "opencode.json",
	} {
		copyFile(t, filepath.Join(repoRoot(), name), filepath.Join(root, name))
	}
	fixture := filepath.Join(t.TempDir(), "fixture")
	build := proc.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", fixture, "./internal/testutil/cmd/fixture")
	build.Dir = repoRoot()
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build policy fixture: %v\n%s", err, out)
	}
	cmd := proc.Command(fixture, "policy")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("policy planted-fault fixture: %v\n%s", err, out)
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
