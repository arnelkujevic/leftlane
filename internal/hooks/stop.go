package hooks

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/arnelkujevic/leftlane/internal/limit"
	"github.com/arnelkujevic/leftlane/internal/policy"
)

const (
	maxExcerptBytes = 8000
	defaultStopSecs = 300
)

var (
	defaultGateFiles = []string{
		"scripts/check.sh", "scripts/try.sh", "scripts/stop.sh", "scripts/limit",
		"scripts/agent", "scripts/land.sh", "scripts/upkeep.sh", "opencode.json",
		"AGENTS.md", "CLAUDE.md", "CODEOWNERS", "docs/CODEOWNERS", "REVIEW.md",
		"scripts/policy.json", "scripts/render-policy.sh",
	}
	defaultGateDirs = []string{".github", ".githooks", ".agents", ".claude", ".codex", ".gemini"}
	sessionIDRe     = regexp.MustCompile(`"session_id"\s*:\s*"([A-Za-z0-9_-]*)"`)
	ansiRe          = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	passLineRe      = regexp.MustCompile(`^\s*(?:ok\s|PASS\b|(?:✓|✔)\s)`)
	strongFailRe    = []*regexp.Regexp{
		regexp.MustCompile(`^\s*(?:(?:FAIL(?:ED|URE)?|ERROR|FATAL)\b|WRONG\b|not ok\b|---\s*FAIL\b|(?:✕|✖|✗|✘|×)\s|E\s{2,})`),
		regexp.MustCompile(`\b(?:AssertionError|Assertion\s+failed|assertion\b[^\n]{0,200}\bfailed|Traceback \(most recent call last\)|panicked at|panic:)`),
		regexp.MustCompile(`\b(?:FAIL|FAILED|FAILURE|ERROR|FATAL):`),
	}
	weakFailRe = regexp.MustCompile(`(?:Exception|[a-z]Error|\bError|\berror\s+[A-Z]+[0-9]+|\b(?:error|fatal)(?:\[[^\]]+\])?):`)
	zeroTailRe = regexp.MustCompile(`^\s*[:=]?\s*0(?:\s*[,;)]|\s*$)`)
	failedEnd  = regexp.MustCompile(`\bFAILED\s*$`)
	zeroFailed = regexp.MustCompile(`(?:^|\s)0\s+FAILED\s*$`)
)

// StopOptions configures a stop-hook run.
type StopOptions struct {
	Dir    string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Env    []string
}

func envLookup(env []string, key string) (string, bool) {
	prefix := key + "="
	val, found := "", false
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			val = kv[len(prefix):]
			found = true
		}
	}
	return val, found
}

func loadGateConfig(dir string) (files, dirs []string, stopSecs int) {
	files = defaultGateFiles
	dirs = defaultGateDirs
	stopSecs = defaultStopSecs
	if cfg, err := policy.LoadHookConfig(filepath.Join(dir, "scripts", "policy.json")); err == nil {
		files = cfg.Files
		dirs = cfg.Directories
		stopSecs = cfg.StopSeconds
	}
	return
}

func parseSessionID(r io.Reader) string {
	if r == nil {
		return "none"
	}
	data, err := io.ReadAll(io.LimitReader(r, 64*1024))
	if err != nil {
		return "none"
	}
	if m := sessionIDRe.FindSubmatch(data); len(m) == 2 && len(m[1]) > 0 {
		return string(m[1])
	}
	return "none"
}

func gitBytes(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	return cmd.Output()
}

func gitOK(dir string, args ...string) bool {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	return cmd.Run() == nil
}

func defaultRemoteBranch(dir string) string {
	for _, ref := range []string{"origin/HEAD", "origin/main", "origin/master"} {
		if gitOK(dir, "rev-parse", "-q", "--verify", "refs/remotes/"+ref) {
			return ref
		}
	}
	return "origin/HEAD"
}

// TreeFingerprint computes a deterministic SHA-1 hash of HEAD, binary diff,
// untracked file contents, modes, and symlink targets.
func TreeFingerprint(dir string) (string, error) {
	h := sha1.New()
	head, err := gitBytes(dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		// Before the first commit, compare staged and working files to the empty tree.
		if !gitOK(dir, "symbolic-ref", "-q", "HEAD") {
			return "", err
		}
		head, err = gitBytes(dir, "hash-object", "-t", "tree", "--stdin")
		if err != nil {
			return "", err
		}
	}
	h.Write(head)
	diff, err := gitBytes(dir, "diff", "--binary", "--no-ext-diff", strings.TrimSpace(string(head)))
	if err != nil {
		return "", err
	}
	h.Write(diff)
	rawUntracked, err := gitBytes(dir, "ls-files", "-o", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}
	for _, item := range bytes.Split(rawUntracked, []byte{0}) {
		if len(item) == 0 {
			continue
		}
		rel := string(item)
		full := filepath.Join(dir, filepath.FromSlash(rel))
		info, err := os.Lstat(full)
		if err != nil {
			fmt.Fprintf(h, "0 %s\x00", rel)
			continue
		}
		fmt.Fprintf(h, "%s %o ", rel, info.Mode())
		if info.Mode()&os.ModeSymlink != 0 {
			target, _ := os.Readlink(full)
			fmt.Fprintf(h, "%s\x00", target)
		} else if info.Mode().IsRegular() {
			data, err := os.ReadFile(full)
			if err == nil {
				h.Write(data)
			}
			h.Write([]byte{0})
		} else {
			h.Write([]byte{0})
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func emitJSON(w io.Writer, key, text string) {
	if !utf8.ValidString(text) {
		var b strings.Builder
		for i := 0; i < len(text); {
			r, size := utf8.DecodeRuneInString(text[i:])
			if r == utf8.RuneError && size == 1 {
				b.WriteByte('?')
			} else {
				b.WriteString(text[i : i+size])
			}
			i += size
		}
		text = b.String()
	}
	payload := map[string]string{}
	if key == "reason" {
		payload["decision"] = "block"
		payload["reason"] = text
	} else {
		payload["systemMessage"] = text
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
	_, _ = w.Write(buf.Bytes())
}

// Excerpt bounds output to <= 8000 bytes, preserving the first failure line,
// a gap marker, and the end of output on valid UTF-8 boundaries.
func Excerpt(raw []byte) string {
	if len(raw) <= maxExcerptBytes {
		return string(raw)
	}
	lines := bytes.SplitAfter(raw, []byte{'\n'})
	hitIdx, hitOff, hitPos := -1, 0, 0
	for _, weak := range []bool{false, true} {
		if hitIdx >= 0 && len(raw)-hitOff > 5000 {
			break
		}
		off := 0
		for i, line := range lines {
			if p := findFailPos(line, weak); p >= 0 {
				hitIdx, hitOff, hitPos = i, off, p
				break
			}
			off += len(line)
		}
	}
	if hitIdx < 0 {
		tail := endPart(raw, maxExcerptBytes-40, len(raw))
		return fmt.Sprintf("... [omitted %d bytes] ...\n%s", len(raw)-len(tail), tail)
	}
	start := hitOff
	back := 0
	for j := hitIdx - 1; j >= 0 && j >= hitIdx-2; j-- {
		back += len(lines[j])
		if back > 500 {
			break
		}
		start = hitOff - back
	}
	if hitPos > 1800 {
		start = hitOff + hitPos - 200
		if start < hitOff {
			start = hitOff
		}
		for start < len(raw) && (raw[start]&0xc0) == 0x80 {
			start++
		}
	}
	if len(raw)-start <= maxExcerptBytes-40 {
		tail := endPart(raw, maxExcerptBytes-40, start)
		return fmt.Sprintf("... [omitted %d bytes] ...\n%s", len(raw)-len(tail), tail)
	}
	lead := ""
	if start > 0 {
		lead = fmt.Sprintf("... [omitted %d bytes] ...\n", start)
	}
	rest := raw[start:]
	avail := maxExcerptBytes - len(lead) - 45
	hmax := avail / 3
	tmax := avail - hmax
	head := headUTF8(rest, hmax)
	minEnd := (hitOff + len(lines[hitIdx])) - start
	if minEnd <= len(head) {
		if nl := bytes.IndexByte(head, '\n'); nl >= 0 && nl+1 >= minEnd {
			head = head[:nl+1]
		}
	}
	tail := endPart(raw, tmax, len(raw))
	omitted := (len(raw) - len(tail)) - (start + len(head))
	sep := "\n"
	if len(head) > 0 && head[len(head)-1] == '\n' {
		sep = ""
	}
	return fmt.Sprintf("%s%s%s... [omitted %d bytes] ...\n%s", lead, head, sep, omitted, tail)
}

func findFailPos(line []byte, weak bool) int {
	clean := ansiRe.ReplaceAll(line, nil)
	if passLineRe.Match(clean) {
		return -1
	}
	if weak {
		if idx := weakFailRe.FindIndex(clean); idx != nil && !zeroTailRe.Match(clean[idx[1]:]) {
			if orig := weakFailRe.FindIndex(line); orig != nil {
				return orig[0]
			}
			return 0
		}
		return -1
	}
	for _, re := range strongFailRe {
		if idx := re.FindIndex(clean); idx != nil {
			after := clean[idx[1]:]
			if bytes.HasSuffix(bytes.TrimSpace(clean[idx[0]:idx[1]]), []byte(":")) ||
				bytes.HasPrefix(after, []byte(":")) || bytes.HasPrefix(after, []byte("=")) {
				if zeroTailRe.Match(after) {
					continue
				}
			}
			if orig := re.FindIndex(line); orig != nil {
				return orig[0]
			}
			return 0
		}
	}
	if failedEnd.Match(clean) && !zeroFailed.Match(clean) {
		if orig := failedEnd.FindIndex(line); orig != nil {
			return orig[0]
		}
		return 0
	}
	return -1
}

func headUTF8(s []byte, n int) []byte {
	if len(s) <= n {
		return s
	}
	c := n
	for c > 0 && c > n-4 && (s[c]&0xc0) == 0x80 {
		c--
	}
	return s[:c]
}

func tailUTF8(s []byte, n int) []byte {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && i < len(s)-n+4 && (s[i]&0xc0) == 0x80 {
		i++
	}
	return s[i:]
}

func endPart(raw []byte, n, maxLimit int) []byte {
	t := tailUTF8(raw, n)
	at := len(raw) - len(t)
	if at < 1 {
		return t
	}
	half := at + len(t)/2
	if maxLimit < half {
		half = maxLimit
	}
	nl := bytes.IndexByte(raw[at-1:], '\n')
	if nl >= 0 {
		pos := at - 1 + nl + 1
		if pos > 0 && pos <= half {
			return raw[pos:]
		}
	}
	return t
}

func changedGateFiles(dir, mainRef string, files, dirs []string) []string {
	seen := map[string]bool{}
	isGate := func(p string) bool {
		if slices.Contains(files, p) {
			return true
		}
		for _, d := range dirs {
			if p == d || strings.HasPrefix(p, d+"/") {
				return true
			}
		}
		return false
	}
	for _, args := range [][]string{
		{"-c", "core.quotePath=false", "diff", "--no-renames", "--name-only", mainRef + "...HEAD"},
		{"-c", "core.quotePath=false", "diff", "--no-renames", "--name-only", "HEAD"},
		{"-c", "core.quotePath=false", "ls-files", "-o", "--exclude-standard"},
	} {
		out, err := gitBytes(dir, args...)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(out), "\n") {
			if line != "" && isGate(line) {
				seen[line] = true
			}
		}
	}
	var out []string
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// RunStop executes the stop-hook verification protocol using internal/limit and
// internal/policy, preserving JSON output and caching semantics.
func RunStop(opts StopOptions) int {
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	env := opts.Env
	if env == nil {
		env = os.Environ()
	}

	gateFiles, gateDirs, stopSecs := loadGateConfig(dir)
	if raw, ok := envLookup(env, "CHECK_LIMIT"); ok && raw != "" {
		n, err := limit.ParseSeconds(raw)
		if err != nil {
			return 1
		}
		stopSecs = n
	}

	session := parseSessionID(opts.Stdin)
	stateRaw, err := gitBytes(dir, "rev-parse", "--git-path", "agent-check")
	if err != nil {
		return 1
	}
	state := strings.TrimSpace(string(stateRaw))
	if !filepath.IsAbs(state) {
		state = filepath.Join(dir, state)
	}
	if err := os.MkdirAll(state, 0o755); err != nil {
		return 1
	}
	triesPath := filepath.Join(state, "tries-"+session)
	greenPath := filepath.Join(state, "green")

	mainRef := defaultRemoteBranch(dir)
	statusOut, err := gitBytes(dir, "status", "--porcelain")
	if err != nil {
		return 1
	}
	if len(bytes.TrimSpace(statusOut)) == 0 && gitOK(dir, "merge-base", "--is-ancestor", "HEAD", "refs/remotes/"+mainRef) {
		return 0
	}

	now, err := TreeFingerprint(dir)
	if err != nil {
		return 1
	}
	if prev, err := os.ReadFile(greenPath); err == nil && strings.TrimSpace(string(prev)) == now {
		return 0
	}

	tmpDir, err := os.MkdirTemp("", "leftlane-stop-")
	if err != nil {
		return 1
	}
	defer os.RemoveAll(tmpDir)
	stepPath := filepath.Join(tmpDir, "step")
	usedPath := filepath.Join(tmpDir, "used")

	var logBuf bytes.Buffer
	runner := `echo scripts/check.sh >"$1"; sh scripts/check.sh || exit $?
[ ! -f scripts/try.sh ] || { echo scripts/try.sh >"$1"; sh scripts/try.sh >"$2" 2>&1; r=$?; cat "$2"; exit $r; }`
	code := limit.Run(stopSecs, []string{"sh", "-c", runner, "_", stepPath, usedPath}, limit.Options{
		Dir:    dir,
		Env:    env,
		Stdout: &logBuf,
		Stderr: &logBuf,
	})
	usedBytes, _ := os.ReadFile(usedPath)
	if code == 124 && len(usedBytes) > 0 {
		logBuf.Write(usedBytes)
	}
	ran := "scripts/check.sh"
	if b, err := os.ReadFile(stepPath); err == nil && strings.TrimSpace(string(b)) != "" {
		ran = strings.TrimSpace(string(b))
	}

	if code == 0 {
		_ = os.Remove(triesPath)
		if after, err := TreeFingerprint(dir); err == nil && after == now {
			_ = os.WriteFile(greenPath, []byte(now+"\n"), 0o600)
		}
		var msgs []string
		if gates := changedGateFiles(dir, mainRef, gateFiles, gateDirs); len(gates) > 0 {
			msgs = append(msgs, "The check is green, but this branch changes what decides that: "+strings.Join(gates, " "))
		}
		if len(bytes.TrimSpace(usedBytes)) > 0 {
			lines := strings.Split(strings.TrimRight(string(usedBytes), "\n"), "\n")
			if len(lines) > 5 {
				lines = lines[len(lines)-5:]
			}
			tail := strings.Join(lines, "\n")
			if len(tail) > 1000 {
				tail = tail[len(tail)-1000:]
			}
			msgs = append(msgs, "scripts/try.sh used it and ended with:\n"+tail)
		}
		if len(msgs) > 0 {
			emitJSON(stdout, "message", strings.Join(msgs, "\n")+"\n")
		}
		return 0
	}

	count := 1
	if b, err := os.ReadFile(triesPath); err == nil {
		count += strings.Count(string(b), "\n")
	}
	f, err := os.OpenFile(triesPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, _ = f.WriteString("try\n")
		_ = f.Close()
	}
	if count > 3 {
		_ = os.Remove(triesPath)
		emitJSON(stdout, "message", ran+" is still red after three tries. This is not done.")
		return 0
	}
	why := ran + " is red."
	if code == 124 {
		why = fmt.Sprintf("%s did not finish in %d seconds and was stopped. Find out what hangs before you raise the limit.", ran, stopSecs)
	}
	hint := ""
	if count == 3 {
		hint = " Two fixes failed here. Before trying a third, state the assumption both shared and test whether it is true."
	}
	msg := why + hint + " If the check itself is wrong or something is out of your reach, do not work around it, say what blocks you. Its output:\n" + Excerpt(logBuf.Bytes())
	emitJSON(stdout, "reason", msg)
	return 0
}
