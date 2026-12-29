package hooks

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/policy"
)

var (
	defaultTokenRe = regexp.MustCompile(`(gh[opsur]_|github_pat_|sk-ant-|sk-proj-|AKIA|xox[bp]-)[A-Za-z0-9_-]{16}`)
	defaultPemRe   = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY( BLOCK)?-----`)
	addedLineRe    = regexp.MustCompile(`^ *\+`)
)

// PrePushOptions configures a pre-push hook run.
type PrePushOptions struct {
	Dir    string
	Remote string
	Stdin  io.Reader
	Stderr io.Writer
}

type keyMatcher struct {
	tokenRe *regexp.Regexp
	pemRe   *regexp.Regexp
}

func loadKeyMatcher(dir string) keyMatcher {
	km := keyMatcher{tokenRe: defaultTokenRe, pemRe: defaultPemRe}
	if cfg, err := policy.LoadHookConfig(filepath.Join(dir, "scripts", "policy.json")); err == nil && cfg.Key != "" {
		// Split on the trailing private-key lookahead pattern used by Perl so RE2 matches identically.
		parts := strings.Split(cfg.Key, "|-----BEGIN ")
		if len(parts) == 2 {
			if re, err := regexp.Compile(parts[0]); err == nil {
				km.tokenRe = re
			}
			pemPart := "-----BEGIN " + strings.TrimSuffix(parts[1], `(?!\0)`)
			if re, err := regexp.Compile(pemPart); err == nil {
				km.pemRe = re
			}
		}
	}
	return km
}

func (km keyMatcher) matchesLine(line []byte) bool {
	if km.tokenRe.Match(line) {
		return true
	}
	for _, idx := range km.pemRe.FindAllIndex(line, -1) {
		if idx[1] == len(line) || line[idx[1]] != 0 {
			return true
		}
	}
	return false
}

func (km keyMatcher) hasKey(dir string, revArgs ...string) (bool, error) {
	msgArgs := append([]string{"log", "--format=%B"}, revArgs...)
	msgOut, err := gitBytes(dir, msgArgs...)
	if err != nil {
		return false, err
	}
	for _, line := range bytes.Split(msgOut, []byte{'\n'}) {
		if km.matchesLine(line) {
			return true, nil
		}
	}
	diffArgs := append([]string{"log", "--cc", "--text", "-U0", "--no-ext-diff", "--no-textconv", "--no-color", "--format="}, revArgs...)
	diffOut, err := gitBytes(dir, diffArgs...)
	if err != nil {
		return false, err
	}
	for _, line := range bytes.Split(diffOut, []byte{'\n'}) {
		if addedLineRe.Match(line) && km.matchesLine(line) {
			return true, nil
		}
	}
	return false, nil
}

func allZeros(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return false
		}
	}
	return true
}

// RunPrePush enforces branch protection on default branches and scans all
// outgoing commits (including intermediate commits) for secret markers.
// Fails closed (exit 1) if git is missing or scanning fails.
func RunPrePush(opts PrePushOptions) int {
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	stdin := opts.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	if _, err := exec.LookPath("git"); err != nil {
		fmt.Fprintf(stderr, "pre-push: git is required: %v\n", err)
		return 1
	}

	defaultRef := ""
	if opts.Remote != "" {
		if out, err := gitBytes(dir, "symbolic-ref", "-q", "--short", "refs/remotes/"+opts.Remote+"/HEAD"); err == nil {
			defaultRef = strings.TrimSpace(string(out))
		}
	}
	if defaultRef == "" {
		if out, err := gitBytes(dir, "symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD"); err == nil {
			defaultRef = strings.TrimSpace(string(out))
		}
	}
	defaultBranch := defaultRef
	if idx := strings.IndexByte(defaultBranch, '/'); idx >= 0 {
		defaultBranch = defaultBranch[idx+1:]
	}

	km := loadKeyMatcher(dir)
	sc := bufio.NewScanner(stdin)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 {
			continue
		}
		newSHA, ref, oldSHA := fields[1], fields[2], fields[3]
		if ref == "refs/heads/main" || ref == "refs/heads/master" || (defaultBranch != "" && ref == "refs/heads/"+defaultBranch) {
			if !allZeros(oldSHA) {
				fmt.Fprintf(stderr, "Pushing to %s is blocked. Push a branch and open a pull request.\n", strings.TrimPrefix(ref, "refs/heads/"))
				return 1
			}
		}
		if allZeros(newSHA) {
			continue
		}
		revArgs := []string{newSHA, "--not", "--remotes"}
		if gitOK(dir, "cat-file", "-e", oldSHA+"^{commit}") {
			revArgs = append(revArgs, oldSHA)
		}
		found, err := km.hasKey(dir, revArgs...)
		if err != nil {
			fmt.Fprintf(stderr, "pre-push: cannot scan outgoing commits: %v\n", err)
			return 1
		}
		if !found {
			continue
		}
		listArgs := append([]string{"rev-list"}, revArgs...)
		revsOut, err := gitBytes(dir, listArgs...)
		if err != nil {
			fmt.Fprintf(stderr, "pre-push: cannot list outgoing commits: %v\n", err)
			return 1
		}
		for _, c := range strings.Fields(string(revsOut)) {
			hit, err := km.hasKey(dir, "-1", c)
			if err != nil {
				fmt.Fprintf(stderr, "pre-push: cannot scan commit %s: %v\n", c, err)
				return 1
			}
			if hit {
				fmt.Fprintf(stderr, "There is a key in commit %s. Take it out of the history, and replace a real one.\n", c)
			}
		}
		return 1
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintf(stderr, "pre-push: cannot read push refs: %v\n", err)
		return 1
	}
	return 0
}
