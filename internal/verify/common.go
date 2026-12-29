// Package verify runs project verification and GitHub team-rule checks in
// disposable clones with bounded process groups and typed JSON decoding.
package verify

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/arnelkujevic/leftlane/internal/limit"
)

// Options configures a verify invocation.
type Options struct {
	KitDir     string
	ProjectDir string
	Team       bool
	Tool       string
	Patches    []string
	Cwd        string
	Stdout     io.Writer
	Stderr     io.Writer
	Env        []string
}

// UsageError reports invalid CLI usage (caller exits 2).
type UsageError struct {
	Msg string
}

func (e *UsageError) Error() string { return e.Msg }

var githubRepoRe = regexp.MustCompile(`^(?:https://github\.com/|ssh://git@github\.com/|git@github\.com:)([\w-]+/[\w.-]+?)(?:\.git)?/?$`)

// ParseGitHubRepo extracts "owner/name" from supported GitHub remote URLs.
// Lookalike hosts and unsupported schemes return "".
func ParseGitHubRepo(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	m := githubRepoRe.FindStringSubmatch(u)
	if m == nil {
		return ""
	}
	return m[1]
}

type session struct {
	kit     string
	project string
	cwd     string
	tmp     string
	outFile string
	stdout  io.Writer
	stderr  io.Writer
	env     []string
	tdir    string
	bad     int
	open    int
	n       int
	baseDir string
	clone   string
	known   string
	defBr   string
}

func newSession(opts Options) (*session, error) {
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	env := opts.Env
	if env == nil {
		env = os.Environ()
	}
	cwd := opts.Cwd
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return nil, err
		}
	}
	kitAbs, err := filepath.Abs(opts.KitDir)
	if err != nil {
		return nil, err
	}
	env = setEnv(env, "GIT_TERMINAL_PROMPT", "0")
	tmp, err := os.MkdirTemp("", "leftlane-verify-")
	if err != nil {
		return nil, err
	}
	s := &session{
		kit:     kitAbs,
		project: opts.ProjectDir,
		cwd:     cwd,
		tmp:     tmp,
		outFile: filepath.Join(tmp, "out"),
		stdout:  stdout,
		stderr:  stderr,
		env:     env,
	}
	if td := getEnv(env, "LEFTLANE_TIMINGS"); td != "" {
		if fi, err := os.Lstat(td); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			if abs, err := filepath.Abs(td); err == nil {
				s.tdir = abs
			}
		}
	}
	return s, nil
}

func (s *session) close() {
	_ = os.RemoveAll(s.tmp)
}

func (s *session) ok(msg string) {
	fmt.Fprintf(s.stdout, "clear      %s\n", msg)
}

func (s *session) fail(msg, logFile string) {
	fmt.Fprintf(s.stdout, "blocked    %s\n", msg)
	s.bad++
	if logFile == "" {
		return
	}
	tailLines(s.stdout, logFile, 5, "           ")
}

func (s *session) you(msg string) {
	fmt.Fprintf(s.stdout, "your turn  %s\n", msg)
	s.open++
}

func (s *session) note(msg string) {
	fmt.Fprintf(s.stdout, "           %s\n", msg)
}

func (s *session) recordPhase(name string, start time.Time, status int) {
	if s.tdir == "" {
		return
	}
	el := time.Since(start).Seconds()
	f, err := os.OpenFile(filepath.Join(s.tdir, "verify.tsv"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(f, "%s\t%.3f\t%d\t1\n", name, el, status)
	_ = f.Close()
}

func resolveInEnv(name string, env []string) string {
	if strings.ContainsRune(name, os.PathSeparator) {
		return name
	}
	for _, dir := range filepath.SplitList(getEnv(env, "PATH")) {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return name
}

func (s *session) api(args ...string) ([]byte, []byte, int) {
	var stdout, stderr bytes.Buffer
	cmdArgs := append([]string{resolveInEnv("gh", s.env), "api"}, args...)
	code := limit.Run(30, cmdArgs, limit.Options{
		Stdout: &stdout,
		Stderr: &stderr,
		Env:    s.env,
	})
	_ = os.WriteFile(s.outFile, stderr.Bytes(), 0o600)
	return stdout.Bytes(), stderr.Bytes(), code
}

func (s *session) limitSeconds() int {
	raw := getEnv(s.env, "LIMIT")
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return n
	}
	return 600
}

func (s *session) runLimited(dir string, seconds int, args ...string) int {
	f, err := os.Create(s.outFile)
	if err != nil {
		return 1
	}
	defer f.Close()
	resolved := append([]string{resolveInEnv(args[0], s.env)}, args[1:]...)
	return limit.Run(seconds, resolved, limit.Options{
		Dir:    dir,
		Stdin:  bytes.NewReader(nil),
		Stdout: f,
		Stderr: f,
		Env:    s.env,
	})
}

func (s *session) runOut(dir string, args ...string) (string, int) {
	var buf bytes.Buffer
	resolved := append([]string{resolveInEnv(args[0], s.env)}, args[1:]...)
	code := limit.Run(30, resolved, limit.Options{
		Dir:    dir,
		Stdin:  bytes.NewReader(nil),
		Stdout: &buf,
		Stderr: io.Discard,
		Env:    s.env,
	})
	return buf.String(), code
}

func (s *session) runRaw(dir string, args ...string) ([]byte, int) {
	var buf bytes.Buffer
	resolved := append([]string{resolveInEnv(args[0], s.env)}, args[1:]...)
	code := limit.Run(30, resolved, limit.Options{
		Dir:    dir,
		Stdin:  bytes.NewReader(nil),
		Stdout: &buf,
		Stderr: io.Discard,
		Env:    s.env,
	})
	return buf.Bytes(), code
}

func tailLines(w io.Writer, path string, n int, prefix string) {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return
	}
	text := strings.TrimSuffix(string(data), "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for _, line := range lines {
		fmt.Fprintf(w, "%s%s\n", prefix, line)
	}
}

func getEnv(env []string, key string) string {
	prefix := key + "="
	val := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			val = kv[len(prefix):]
		}
	}
	return val
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, prefix) {
			out = append(out, kv)
		}
	}
	return append(out, prefix+value)
}

func unsetEnv(env []string, keys ...string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		drop := false
		for _, k := range keys {
			if strings.HasPrefix(kv, k+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}
