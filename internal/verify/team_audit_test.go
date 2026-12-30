//go:build unix

package verify

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndependentReviewRolloutFixturesAndAPICount(t *testing.T) {
	root := repoRoot(t)
	tmp := t.TempDir()
	proj := filepath.Join(tmp, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, proj, "init", "-q")
	runGit(t, proj, "remote", "add", "origin", "https://github.com/nobody/leftlane-audit.git")

	mockGH := `#!/bin/sh
echo "$*" >>"$HUB/calls"
case "$2" in
repos/nobody/leftlane-audit) echo '{"default_branch":"main","security_and_analysis":{"secret_scanning":{"status":"enabled"},"secret_scanning_push_protection":{"status":"enabled"}}}' ;;
*/code-scanning/default-setup) echo '{"state":"configured"}' ;;
*/vulnerability-alerts) echo '{}' ;;
*/automated-security-fixes) echo '{}' ;;
*/private-vulnerability-reporting) echo '{}' ;;
*/rules/branches/main) cat "$HUB/rules" ;;
*/rulesets/30450477) cat "$HUB/details" ;;
*/git/trees/main?recursive=1) echo '{"truncated":false,"tree":[{"path":".github/CODEOWNERS","type":"blob"},{"path":"scripts/check.sh","type":"blob"}]}' ;;
*/contents/.github/CODEOWNERS?ref=main) echo '* @independent-reviewer' ;;
*/codeowners/errors?ref=main) echo '{"errors":[]}' ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(proj, "gh"), []byte(mockGH), 0o755); err != nil {
		t.Fatal(err)
	}
	rawRS, err := os.ReadFile(filepath.Join(root, "ruleset.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rs struct {
		Rules []map[string]any `json:"rules"`
	}
	if err := json.Unmarshal(rawRS, &rs); err != nil {
		t.Fatal(err)
	}
	for _, r := range rs.Rules {
		r["ruleset_id"] = 30450477
	}
	soloBytes, _ := json.Marshal(rs.Rules)

	env := setEnv(setEnv(os.Environ(), "PATH", proj+":"+os.Getenv("PATH")), "HUB", proj)
	countCalls := func() int {
		b, err := os.ReadFile(filepath.Join(proj, "calls"))
		if err != nil || len(b) == 0 {
			return 0
		}
		return strings.Count(strings.TrimSpace(string(b)), "\n") + 1
	}

	// 1. Solo fixture (mirrors main ruleset on 2026-12-29): blocks on approvals=0 and owner coverage.
	_ = os.Remove(filepath.Join(proj, "calls"))
	_ = os.WriteFile(filepath.Join(proj, "rules"), soloBytes, 0o600)
	_ = os.WriteFile(filepath.Join(proj, "details"), []byte(`{"bypass_actors":[]}`), 0o600)
	var soloOut bytes.Buffer
	soloCode := Run(Options{KitDir: root, ProjectDir: proj, Team: true, Stdout: &soloOut, Env: env})
	if soloCode != 1 || !strings.Contains(soloOut.String(), "blocked    minimum approvals: 0") || !strings.Contains(soloOut.String(), "blocked    owner coverage: unknown or owner review not required") {
		t.Fatalf("solo fixture unexpected: exit=%d\n%s", soloCode, soloOut.String())
	}
	t.Logf("solo fixture: exit=%d api_calls=%d", soloCode, countCalls())

	// 2. Fully protected fixture: passes (0) with required CI, 1 approval, stale dismissal, CODEOWNERS, no bypass.
	for _, r := range rs.Rules {
		if r["type"] == "pull_request" {
			p := r["parameters"].(map[string]any)
			p["required_approving_review_count"] = 1
			p["require_code_owner_review"] = true
		}
	}
	protBytes, _ := json.Marshal(rs.Rules)
	_ = os.Remove(filepath.Join(proj, "calls"))
	_ = os.WriteFile(filepath.Join(proj, "rules"), protBytes, 0o600)
	_ = os.WriteFile(filepath.Join(proj, "details"), []byte(`{"bypass_actors":[]}`), 0o600)
	var protOut bytes.Buffer
	protCode := Run(Options{KitDir: root, ProjectDir: proj, Team: true, Stdout: &protOut, Env: env})
	if protCode != 0 || !strings.Contains(protOut.String(), "clear      minimum approvals: 1") || !strings.Contains(protOut.String(), "clear      owner coverage: policy files require code owner review") {
		t.Fatalf("protected fixture unexpected: exit=%d\n%s", protCode, protOut.String())
	}
	t.Logf("protected fixture: exit=%d api_calls=%d", protCode, countCalls())

	// 3. Hidden ruleset (bypass_actors omitted): stays unverified/blocked.
	_ = os.Remove(filepath.Join(proj, "calls"))
	_ = os.WriteFile(filepath.Join(proj, "details"), []byte(`{}`), 0o600)
	var hidOut bytes.Buffer
	hidCode := Run(Options{KitDir: root, ProjectDir: proj, Team: true, Stdout: &hidOut, Env: env})
	if hidCode != 1 || !strings.Contains(hidOut.String(), "blocked    bypass permissions for ruleset 30450477: unknown") {
		t.Fatalf("hidden ruleset unexpected: exit=%d\n%s", hidCode, hidOut.String())
	}
	t.Logf("hidden ruleset fixture: exit=%d api_calls=%d", hidCode, countCalls())
}
