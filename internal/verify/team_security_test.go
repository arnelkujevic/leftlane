//go:build unix

package verify

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTeamSecurityStates(t *testing.T) {
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	mock := `#!/bin/sh
case "$2" in
*/code-scanning/default-setup)
  case "$MODE" in disabled) echo '{"state":"not-configured"}' ;; unknown) echo 'gh: forbidden' >&2; exit 1 ;; *) echo '{"state":"configured"}' ;; esac ;;
*/code-scanning/analyses?per_page=1) echo '[]' ;;
*/vulnerability-alerts|*/automated-security-fixes)
  case "$MODE" in disabled) echo 'gh: Not Found (HTTP 404)' >&2 ;; unknown) echo 'gh: forbidden' >&2 ;; *) echo '{}' ;; esac
  [ "$MODE" = enabled ] ;;
*/private-vulnerability-reporting)
  case "$MODE" in enabled) echo '{}' ;; unknown|disabled) echo 'gh: Not Found (HTTP 404)' >&2; exit 1 ;; esac ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(mock), 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		mode string
		repo string
		want string
	}{
		{"enabled", `{"security_and_analysis":{"secret_scanning":{"status":"enabled"},"secret_scanning_push_protection":{"status":"enabled"}}}`, "Security posture: 6 probes (6 clear, 0 disabled, 0 unverified)"},
		{"disabled", `{"security_and_analysis":{"secret_scanning":{"status":"disabled"},"secret_scanning_push_protection":{"status":"disabled"}}}`, "Security posture: 6 probes (0 clear, 5 disabled, 1 unverified)"},
		{"unknown", `{}`, "Security posture: 6 probes (0 clear, 0 disabled, 6 unverified)"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			var out bytes.Buffer
			s := &session{
				stdout:  &out,
				outFile: filepath.Join(tmp, "gh.err"),
				env: []string{
					"PATH=" + bin,
					"MODE=" + tc.mode,
					"GIT_CONFIG_GLOBAL=/dev/null",
				},
			}
			s.teamSecurity("repos/nobody/repo", []byte(tc.repo))
			if !strings.Contains(out.String(), tc.want) {
				t.Fatalf("got:\n%s\nwant summary %q", out.String(), tc.want)
			}
		})
	}
}
