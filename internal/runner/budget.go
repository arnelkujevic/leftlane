// Package runner executes writer and reviewer commands under one bounded,
// process-group-isolated budget with strict preflight probing, offline mode,
// finding deduplication, and sanitized receipt recording.
package runner

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arnelkujevic/leftlane/internal/limit"
)

// DefaultEachSeconds matches LIMIT=${LIMIT:-3600} in scripts/upkeep.sh.
const DefaultEachSeconds = 3600

// ParseBudget parses AGENT_BUDGET_SECONDS (positive whole integer up to 9 digits,
// leading zeros allowed). Empty string means unbounded (0, nil).
func ParseBudget(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	trimmed := strings.TrimLeft(raw, "0")
	if trimmed == "" || len(trimmed) > 9 {
		return 0, fmt.Errorf("AGENT_BUDGET_SECONDS has to be a whole number of seconds above 0")
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < '0' || trimmed[i] > '9' {
			return 0, fmt.Errorf("AGENT_BUDGET_SECONDS has to be a whole number of seconds above 0")
		}
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("AGENT_BUDGET_SECONDS has to be a whole number of seconds above 0")
	}
	return n, nil
}

// RunResult captures the outcome of one bounded writer or reviewer invocation.
type RunResult struct {
	Stdout    string
	Stderr    string
	ExitCode  int
	OutOfTime bool
	Elapsed   time.Duration
}

// Runner coordinates writer and reviewer invocations sharing a single budget.
type Runner struct {
	BudgetSeconds int
	EachSeconds   int
	// Offline forbids falling back to inherited AGENT, REVIEW_AGENT, or
	// REVIEW_ISOLATION environment variables.
	Offline bool
	// WriterCmd and ReviewCmd are explicit shell commands receiving the prompt
	// as their last argument ($1).
	WriterCmd       string
	ReviewCmd       string
	ReviewSet       bool   // distinguishes unset REVIEW_AGENT from explicitly empty ""
	ReviewIsolation string // "" or "strict"
	Dir             string
	Env             []string
	Now             func() time.Time

	spentMs       int64
	WriterCalls   int
	ReviewerCalls int
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runner) each() int {
	if r.EachSeconds > 0 {
		return r.EachSeconds
	}
	return DefaultEachSeconds
}

func (r *Runner) env() []string {
	if r.Env != nil {
		return r.Env
	}
	return os.Environ()
}

// SpentMillis returns total elapsed agent time recorded against the shared budget.
func (r *Runner) SpentMillis() int64 { return r.spentMs }

// RestoreSpentMillis resumes the shared budget from a durable work record.
func (r *Runner) RestoreSpentMillis(ms int64) error {
	if ms < 0 {
		return fmt.Errorf("spent budget cannot be negative")
	}
	r.spentMs = ms
	return nil
}

// UsedUpMessage returns the standard budget exhaustion message matching upkeep.sh.
func (r *Runner) UsedUpMessage() string {
	return fmt.Sprintf("The time for all agents of this job (AGENT_BUDGET_SECONDS=%d) was used up", r.BudgetSeconds)
}

// ResolveDefaultAgent mirrors scripts/agent invocation order (claude -> codex -> gemini).
func ResolveDefaultAgent(env []string) (string, bool) {
	pathVal := getEnv(env, "PATH")
	order := []struct {
		bin string
		cmd string
	}{
		{"claude", "claude -p --permission-mode auto"},
		{"codex", "codex exec -s workspace-write"},
		{"gemini", "gemini --sandbox --approval-mode yolo -p"},
	}
	for _, entry := range order {
		if _, err := lookPathInPath(entry.bin, pathVal); err == nil {
			return entry.cmd, true
		}
	}
	return "", false
}

// RunWriter runs the writer command under the shared budget.
// A launcher exit code of 125 does NOT set OutOfTime; only the budget
// calculation can report exhaustion.
func (r *Runner) RunWriter(prompt string) RunResult {
	if r.Offline && r.WriterCmd == "" {
		return RunResult{
			ExitCode: 127,
			Stderr:   "offline mode forbids inherited model adapters\n",
		}
	}
	cmdStr := r.WriterCmd
	if cmdStr == "" {
		var ok bool
		cmdStr, ok = ResolveDefaultAgent(r.env())
		if !ok {
			return RunResult{
				ExitCode: 127,
				Stderr:   "no agent found, name one with AGENT=\n",
			}
		}
	}
	return r.runBounded(cmdStr, prompt, false)
}

// RunReviewer runs the reviewer command strictly separated from the writer.
// Blank or whitespace-only output fails with exit 1 and is never treated as
// approval. When ReviewIsolation is set, only "strict"
// with a passing Preflight is allowed before any model call.
func (r *Runner) RunReviewer(prompt string) RunResult {
	if r.Offline && !r.ReviewSet && r.ReviewCmd == "" && r.WriterCmd == "" {
		return RunResult{
			ExitCode: 127,
			Stderr:   "offline mode forbids inherited model adapters\n",
		}
	}
	if r.ReviewIsolation != "" {
		if r.ReviewIsolation != "strict" {
			return RunResult{ExitCode: 1, Stderr: "unsupported REVIEW_ISOLATION mode\n"}
		}
		if r.ReviewCmd == "" {
			return RunResult{ExitCode: 1, Stderr: "unverified\n"}
		}
		status, label := Preflight(r.ReviewCmd, r.env())
		if status != 0 {
			return RunResult{ExitCode: 1, Stderr: label + "\n"}
		}
		res := r.runBounded(quoteShellArg(r.ReviewCmd), prompt, true)
		if res.ExitCode != 0 {
			return res
		}
		if !hasNonWhitespace(res.Stdout) {
			res.ExitCode = 1
			res.Stderr += "REVIEW_AGENT returned no review\n"
		}
		return res
	}
	if !r.ReviewSet && r.ReviewCmd == "" {
		return r.RunWriter(prompt)
	}
	if r.ReviewCmd == "" {
		return RunResult{ExitCode: 127, Stderr: "REVIEW_AGENT is empty\n"}
	}
	res := r.runBounded(r.ReviewCmd, prompt, true)
	if res.ExitCode != 0 {
		return res
	}
	if !hasNonWhitespace(res.Stdout) {
		res.ExitCode = 1
		res.Stderr += "REVIEW_AGENT returned no review\n"
	}
	return res
}

func (r *Runner) runBounded(cmdStr, prompt string, isReview bool) RunResult {
	env := r.env()
	if r.Offline {
		env = stripAdapterEnv(env)
	}
	if r.BudgetSeconds <= 0 {
		r.countCall(isReview)
		return execAgent(cmdStr, prompt, r.each(), r.Dir, env, r.now)
	}
	left := int64(r.BudgetSeconds) - r.spentMs/1000
	if r.spentMs%1000 != 0 {
		left--
	}
	if left <= 0 {
		return RunResult{ExitCode: 125, OutOfTime: true}
	}
	alone := int64(r.each())
	if left < alone {
		alone = left
	}
	r.countCall(isReview)
	res := execAgent(cmdStr, prompt, int(alone), r.Dir, env, r.now)
	r.spentMs += res.Elapsed.Milliseconds()
	if res.ExitCode == 124 && alone == left {
		res.ExitCode = 125
		res.OutOfTime = true
	}
	return res
}

func (r *Runner) countCall(isReview bool) {
	if isReview {
		r.ReviewerCalls++
	} else {
		r.WriterCalls++
	}
}

func execAgent(cmdStr, prompt string, seconds int, dir string, env []string, now func() time.Time) RunResult {
	shPath := resolveBinary("sh", env)
	var outBuf, errBuf bytes.Buffer
	t0 := now()
	code := limit.Run(seconds, []string{shPath, "-c", cmdStr + ` "$1"`, "agent", prompt}, limit.Options{
		Dir:    dir,
		Stdin:  io.LimitReader(bytes.NewReader(nil), 0),
		Stdout: &outBuf,
		Stderr: &errBuf,
		Env:    env,
		Now:    now,
	})
	elapsed := now().Sub(t0)
	return RunResult{
		Stdout:   outBuf.String(),
		Stderr:   errBuf.String(),
		ExitCode: code,
		Elapsed:  elapsed,
	}
}

func quoteShellArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func hasNonWhitespace(s string) bool {
	return strings.TrimSpace(s) != ""
}

func stripAdapterEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, "AGENT=") || strings.HasPrefix(kv, "REVIEW_AGENT=") || strings.HasPrefix(kv, "REVIEW_ISOLATION=") {
			continue
		}
		out = append(out, kv)
	}
	return out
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

func lookPathInPath(name, pathVal string) (string, error) {
	for _, dir := range filepath.SplitList(pathVal) {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, name)
		fi, err := os.Stat(p)
		if err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

func resolveBinary(name string, env []string) string {
	if strings.ContainsRune(name, os.PathSeparator) {
		return name
	}
	if p, err := lookPathInPath(name, getEnv(env, "PATH")); err == nil {
		return p
	}
	return name
}
