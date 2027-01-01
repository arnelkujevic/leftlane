//go:build unix

package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/arnelkujevic/leftlane/internal/limit"
	"github.com/arnelkujevic/leftlane/internal/snapshot"
)

// Run executes either team-rule verification (opts.Team == true) or full
// project verification in disposable clones. Returns 0 when nothing is blocked,
// 1 when one or more checks are blocked, and 2 on usage or setup errors.
func Run(opts Options) int {
	if opts.ProjectDir == "" {
		stderr := opts.Stderr
		if stderr == nil {
			stderr = os.Stderr
		}
		fmt.Fprintln(stderr, "verify: project directory is required")
		return 2
	}
	if opts.KitDir == "" {
		stderr := opts.Stderr
		if stderr == nil {
			stderr = os.Stderr
		}
		fmt.Fprintln(stderr, "verify: --kit directory is required")
		return 2
	}
	s, err := newSession(opts)
	if err != nil {
		stderr := opts.Stderr
		if stderr == nil {
			stderr = os.Stderr
		}
		fmt.Fprintf(stderr, "verify: %v\n", err)
		return 2
	}
	defer s.close()

	top, rc := s.runOut("", "git", "-C", opts.ProjectDir, "rev-parse", "--show-toplevel")
	if rc != 0 || strings.TrimSpace(top) == "" {
		return 2
	}
	s.project = strings.TrimSpace(top)

	if opts.Team {
		return s.runTeam()
	}
	return s.runProject(opts.Tool, opts.Patches)
}

type agentEntry struct {
	name  string
	file  string
	event string
}

var (
	envFileRe      = regexp.MustCompile(`(^|/)\.env(\..*)?$`)
	envExampleRe   = regexp.MustCompile(`\.example$`)
	pinnedActionRe = regexp.MustCompile(`@[0-9a-f]{40}`)
	ifOrContRe     = regexp.MustCompile(`^[ \t-]*(if|continue-on-error):`)
	writePermRe    = regexp.MustCompile(`:[ \t]*write`)
	tomlServerRe   = regexp.MustCompile(`^\s*\[?\s*mcp_servers\.(?:"([^"]+)"|'([^']+)'|([\w-]+))`)
	treeLineRe     = regexp.MustCompile(`├─|└─|\|-- |` + "`" + `-- `)
	treeItemRe     = regexp.MustCompile("^([ \\t]*)(?:[-*] )?`?([\\w.-]+/?)`?(?:\\s+(?:#|[-:]\\s).*)?\\s*$")
	shoutWordRe    = regexp.MustCompile(`\b(IMPORTANT|MUST|CRITICAL|ALWAYS|NEVER)\b`)
	shFenceOpenRe  = regexp.MustCompile("^```(sh|shell|bash|zsh)([ \\t].*)?$")
	runKeyRe       = regexp.MustCompile(`^(\s*(?:-\s+)?)run:\s*(.*)`)
	leadingWSRe    = regexp.MustCompile(`^(\s*)\S`)
)

var requiredProjectFiles = []string{
	"leftlane", "leftlane.pin", "leftlane.json", "scripts/check.sh", "scripts/try.sh", "scripts/stop.sh", "scripts/limit",
	"scripts/agent", "scripts/land.sh", "scripts/upkeep.sh", ".githooks/pre-push",
	".agents/cleanup.md", ".agents/ticket.md", ".github/workflows/check.yml",
	".github/workflows/copilot-setup-steps.yml", ".github/agents/maintainer.agent.md", ".github/copilot-instructions.md",
	".github/dependabot.yml", ".github/PULL_REQUEST_TEMPLATE.md",
	".github/ISSUE_TEMPLATE/task.yml", ".github/ISSUE_TEMPLATE/bug.yml",
	".github/ISSUE_TEMPLATE/epic.yml", "AGENTS.md",
}

var lfCheckFiles = []string{
	"leftlane", "leftlane.pin", "leftlane.json", "scripts/check.sh", "scripts/try.sh", "scripts/stop.sh", "scripts/limit",
	"scripts/agent", "scripts/land.sh", "scripts/upkeep.sh", ".githooks/pre-push",
}

func (s *session) detectDefaultBranch() {
	out, rc := s.runOut("", "git", "-C", s.project, "ls-remote", "--symref", "origin", "HEAD")
	if rc == 0 {
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "ref: refs/heads/") {
				if idx := strings.LastIndexAny(line, " \t"); idx > 0 && strings.TrimSpace(line[idx:]) == "HEAD" {
					s.defBr = strings.TrimSpace(strings.TrimPrefix(line[:idx], "ref: refs/heads/"))
					break
				}
			}
		}
	}
	knownOut, krc := s.runOut("", "git", "-C", s.project, "symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD")
	if krc == 0 {
		s.known = strings.TrimPrefix(strings.TrimSpace(knownOut), "origin/")
	}
	if s.defBr == "" {
		s.defBr = s.known
	}
	if s.defBr == "" {
		for _, b := range []string{"main", "master"} {
			if _, rc := s.runOut("", "git", "-C", s.project, "rev-parse", "-q", "--verify", "refs/heads/"+b); rc == 0 {
				s.defBr = b
				break
			}
		}
	}
	if s.defBr == "" {
		s.defBr = "main"
	}
}

func (s *session) fresh() bool {
	ft0 := time.Now()
	if s.baseDir == "" {
		base := filepath.Join(s.tmp, "base")
		if _, rc := s.runOut("", "git", "clone", "-q", "--no-local", s.project, base); rc != 0 {
			fmt.Fprintf(s.stdout, "cannot clone %s\n", s.project)
			return false
		}
		if err := s.copyHookPin(base); err != nil {
			s.fail("cannot verify local hook pin: "+err.Error(), "")
			return false
		}
		s.baseDir = base
		_, _ = s.runOut("", "git", "-C", base, "config", "user.name", "verify")
		_, _ = s.runOut("", "git", "-C", base, "config", "user.email", "verify@example.com")
		_, _ = s.runOut("", "git", "-C", base, "config", "commit.gpgsign", "false")
		if s.defBr == "main" || s.defBr == "master" || s.known != "" {
			ref, rc := s.runOut("", "git", "-C", s.project, "rev-parse", "-q", "--verify", "refs/remotes/origin/"+s.defBr)
			if rc != 0 || strings.TrimSpace(ref) == "" {
				ref, _ = s.runOut("", "git", "-C", s.project, "rev-parse", "HEAD")
			}
			ref = strings.TrimSpace(ref)
			_, _ = s.runOut("", "git", "-C", base, "update-ref", "refs/remotes/origin/"+s.defBr, ref)
			_, _ = s.runOut("", "git", "-C", base, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/"+s.defBr)
		} else {
			_, _ = s.runOut("", "git", "-C", base, "symbolic-ref", "-d", "refs/remotes/origin/HEAD")
		}
		incPath := filepath.Join(base, ".worktreeinclude")
		if fi, err := os.Stat(incPath); err == nil && !fi.IsDir() {
			out, rc := s.runOut("", "git", "-C", s.project, "ls-files", "--others", "--ignored", "--exclude-from="+incPath)
			if rc == 0 {
				for _, f := range strings.Split(out, "\n") {
					if f == "" {
						continue
					}
					dst := filepath.Join(base, f)
					_ = os.MkdirAll(filepath.Dir(dst), 0o755)
					_, _ = s.runOut("", "cp", "-p", filepath.Join(s.project, f), dst)
				}
			}
		}
	}
	s.n++
	dst := filepath.Join(s.tmp, strconv.Itoa(s.n))
	if _, rc := s.runOut("", "cp", "-Rp", s.baseDir, dst); rc != 0 {
		fmt.Fprintf(s.stdout, "cannot copy %s\n", s.project)
		return false
	}
	s.clone = dst
	s.recordPhase("fresh", ft0, 0)
	return true
}

func (s *session) check(seconds int) int {
	if seconds <= 0 {
		seconds = s.limitSeconds()
	}
	return s.runLimited(s.clone, seconds, "sh", "scripts/check.sh")
}

func (s *session) mustBeRed(label string, show bool) {
	r := s.check(0)
	switch r {
	case 0:
		s.fail(label+": check stayed green", s.outFile)
	case 124:
		s.fail(label+": check never ended", s.outFile)
	default:
		s.ok(label + ": check is red")
		if show {
			tailLines(s.stdout, s.outFile, 3, "           ")
		}
	}
}

func (s *session) runProject(tool string, patches []string) int {
	s.detectDefaultBranch()

	pt0 := time.Now()
	fmt.Fprintln(s.stdout, "== Files")
	if !s.fresh() {
		return 2
	}
	if status, _ := s.runOut("", "git", "-C", s.project, "status", "--porcelain"); strings.TrimSpace(status) != "" {
		fmt.Fprintln(s.stdout, "Only the last commit counts, there are changes after it.")
	}
	s.phaseFiles()
	s.recordPhase("files", pt0, s.bad)

	pt0 = time.Now()
	fmt.Fprintln(s.stdout, "== Agents")
	agents, startCmd := s.phaseAgents()
	s.recordPhase("agents", pt0, s.bad)

	pt0 = time.Now()
	fmt.Fprintln(s.stdout, "== Push")
	remote := s.phasePush(startCmd)
	s.recordPhase("push", pt0, s.bad)

	pt0 = time.Now()
	fmt.Fprintln(s.stdout, "== Check")
	if !s.fresh() {
		return 2
	}
	if s.check(0) == 0 {
		s.ok("good code: check is green")
		s.recordPhase("check_good", pt0, 0)
		pt0 = time.Now()
	} else {
		s.fail("good code: check is red, so the rest was not tried", s.outFile)
		s.recordPhase("check_good", pt0, 1)
		fmt.Fprintf(s.stdout, "\n%d blocked, %d for you\n", s.bad, s.open)
		return 1
	}

	if !s.fresh() {
		return 2
	}
	if s.runLimited(s.clone, s.limitSeconds(), "sh", "scripts/try.sh") != 0 {
		s.fail("scripts/try.sh: using the project fails", s.outFile)
	} else if fi, err := os.Stat(s.outFile); err != nil || fi.Size() == 0 {
		s.fail("scripts/try.sh: shows nothing", "")
	} else {
		s.ok("scripts/try.sh: the project was used, look if it really runs it, and tries something that has to be refused")
		tailLines(s.stdout, s.outFile, 3, "           ")
	}
	s.recordPhase("check_try", pt0, s.bad)

	pt0 = time.Now()
	if !s.fresh() {
		return 2
	}
	s.phaseTokenAndStop(agents)
	s.recordPhase("check_token_stop", pt0, s.bad)

	pt0 = time.Now()
	s.phaseToolChecks(tool, agents)
	s.recordPhase("check_hang", pt0, s.bad)

	pt0 = time.Now()
	s.phasePatches(patches)
	s.recordPhase("check_patches", pt0, s.bad)

	pt0 = time.Now()
	fmt.Fprintln(s.stdout, "== AGENTS.md")
	s.phaseAgentsMD()
	s.recordPhase("agents_md", pt0, s.bad)

	pt0 = time.Now()
	fmt.Fprintln(s.stdout, "== Jobs without you")
	s.phaseJobs(remote)
	s.recordPhase("jobs_upkeep", pt0, s.bad)

	pt0 = time.Now()
	fmt.Fprintln(s.stdout, "== GitHub")
	s.phaseGitHub()
	s.recordPhase("github", pt0, s.bad)

	fmt.Fprintf(s.stdout, "\n%d blocked, %d for you\n", s.bad, s.open)
	if s.bad == 0 {
		return 0
	}
	return 1
}

func (s *session) phaseFiles() {
	all := true
	part := func(label string, ok bool) {
		if !ok {
			s.fail(label, "")
			all = false
		}
	}
	for _, f := range requiredProjectFiles {
		fi, err := os.Stat(filepath.Join(s.clone, f))
		part(f+" exists", err == nil && !fi.IsDir() && fi.Size() > 0)
	}
	if fileExists(filepath.Join(s.clone, "CLAUDE.md")) || fileExists(filepath.Join(s.clone, ".claude/settings.json")) {
		part("CLAUDE.md loads AGENTS.md", hasExactLine(filepath.Join(s.clone, "CLAUDE.md"), "@AGENTS.md"))
	}
	_, rc1 := s.runOut(s.clone, "git", "check-ignore", "-q", "--no-index", ".env")
	_, rc2 := s.runOut(s.clone, "git", "check-ignore", "-q", "--no-index", ".env.local")
	part(".env and .env.local are ignored", rc1 == 0 && rc2 == 0)
	_, rcEx := s.runOut(s.clone, "git", "check-ignore", "-q", "--no-index", ".env.example")
	part(".env.example is not ignored", rcEx != 0)
	eolArgs := append([]string{"git", "check-attr", "eol", "--"}, lfCheckFiles...)
	eolOut, _ := s.runOut(s.clone, eolArgs...)
	eolOK := true
	for _, line := range strings.Split(strings.TrimSuffix(eolOut, "\n"), "\n") {
		if line != "" && !strings.HasSuffix(line, ": lf") {
			eolOK = false
			break
		}
	}
	part("scripts and hooks keep LF, also on Windows", eolOK)
	lsOut, _ := s.runOut(s.clone, "git", "ls-files")
	noEnv := true
	for _, f := range strings.Split(lsOut, "\n") {
		if f != "" && envFileRe.MatchString(f) && !envExampleRe.MatchString(f) {
			noEnv = false
			break
		}
	}
	part("no .env file is in git", noEnv)

	instPath := filepath.Join(s.clone, ".agents/installed")
	kitVerBytes, _ := os.ReadFile(filepath.Join(s.kit, "VERSION"))
	kitVer := strings.TrimSpace(string(kitVerBytes))
	if fi, err := os.Stat(instPath); err != nil || fi.Size() == 0 {
		s.fail(fmt.Sprintf("snapshot: .agents/installed is missing. Run leftlane snapshot --kit %q %q", s.kit, s.project), "")
	} else {
		instBytes, _ := os.ReadFile(instPath)
		firstLine := strings.SplitN(string(instBytes), "\n", 2)[0]
		wantHeader := "Leftlane " + kitVer
		if firstLine != wantHeader {
			s.note(fmt.Sprintf("snapshot: installed was %s, this is %s. Not compared", firstLine, kitVer))
		} else if printed, err := snapshot.Build(s.kit, s.clone); err != nil {
			_ = os.WriteFile(s.outFile, []byte(err.Error()+"\n"), 0o600)
			s.fail(fmt.Sprintf("snapshot: cannot rebuild the list. Check the kit and run leftlane snapshot --kit %q --print %q", s.kit, s.project), s.outFile)
		} else if !bytes.Equal(printed, instBytes) {
			wrong := diffSnapshotPaths(instBytes, printed)
			if wrong == "" {
				wrong = "unexpected entries or order"
			}
			s.fail("snapshot: does not match what was installed: "+wrong, "")
		} else {
			own := changedSnapshotFiles(s.clone, printed)
			msg := "snapshot: " + firstLine
			if own != "" {
				msg += ", changed by this project:" + own
			}
			s.ok(msg)
		}
	}

	wfPath := filepath.Join(s.clone, ".github/workflows/check.yml")
	if wfBytes, err := os.ReadFile(wfPath); err == nil {
		wfLines := stripYAMLComments(string(wfBytes))
		wf := strings.Join(wfLines, "\n")
		runs := extractWorkflowRuns(wfLines)
		part("workflow runs scripts/check.sh", strings.Contains(runs, "scripts/check.sh"))
		part("workflow runs scripts/try.sh", strings.Contains(runs, "scripts/try.sh"))
		part("workflow runs on pull requests", strings.Contains(wf, "pull_request") && !strings.Contains(wf, "pull_request_target"))
		part("workflow has read-only permissions", strings.Contains(wf, "permissions:") && !writePermRe.MatchString(wf))
		part("workflow has a timeout", strings.Contains(wf, "timeout-minutes:"))
		noIf := true
		for _, line := range wfLines {
			if ifOrContRe.MatchString(line) {
				noIf = false
				break
			}
		}
		part("workflow has no if: and no continue-on-error", noIf)
		actionsOK := true
		for _, line := range wfLines {
			if strings.Contains(line, "uses:") && !strings.Contains(line, "uses: ./") && !strings.Contains(line, "uses:\t./") {
				if !pinnedActionRe.MatchString(line) {
					actionsOK = false
					break
				}
			}
		}
		part("actions are pinned to a commit", actionsOK)
	}
	if all {
		s.ok("every file is there, and .env files stay out of git")
	}
}

func diffSnapshotPaths(have, want []byte) string {
	haveSet := make(map[string]bool)
	for _, line := range strings.Split(string(have), "\n") {
		if line != "" {
			haveSet[line] = true
		}
	}
	var wrong []string
	for _, line := range strings.Split(string(want), "\n") {
		if line == "" || haveSet[line] {
			continue
		}
		if _, rest, ok := strings.Cut(line, " "); ok {
			wrong = append(wrong, rest)
		}
	}
	return strings.Join(wrong, " ")
}

func changedSnapshotFiles(dir string, manifest []byte) string {
	lines := strings.Split(string(manifest), "\n")
	var out strings.Builder
	for i, line := range lines {
		if i == 0 || line == "" {
			continue
		}
		hash, path, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		var buf bytes.Buffer
		cmd := exec.Command("git", "-C", dir, "hash-object", "--no-filters", path)
		cmd.Stdout = &buf
		if err := cmd.Run(); err != nil || strings.TrimSpace(buf.String()) != hash {
			out.WriteByte(' ')
			out.WriteString(path)
		}
	}
	return out.String()
}

func stripYAMLComments(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

func extractWorkflowRuns(lines []string) string {
	var out strings.Builder
	inBlock := false
	blockIndent := 0
	for _, line := range lines {
		if inBlock {
			if m := leadingWSRe.FindStringSubmatch(line); m != nil && len(m[1]) <= blockIndent {
				inBlock = false
			} else {
				out.WriteString(line)
				out.WriteByte('\n')
				continue
			}
		}
		if m := runKeyRe.FindStringSubmatch(line); m != nil {
			rhs := m[2]
			if strings.HasPrefix(rhs, "|") || strings.HasPrefix(rhs, ">") {
				inBlock = true
				blockIndent = len(m[1])
			} else {
				out.WriteString(rhs)
				out.WriteByte('\n')
			}
		}
	}
	return out.String()
}

func stopOf(path, event string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return ""
	}
	for _, group := range doc.Hooks[event] {
		for _, h := range group.Hooks {
			if h.Command == "./leftlane hook stop" || strings.Contains(h.Command, "stop.sh") {
				return h.Command
			}
		}
	}
	return ""
}

func (s *session) phaseAgents() ([]agentEntry, string) {
	specs := []agentEntry{
		{name: "Claude", file: ".claude/settings.json", event: "Stop"},
		{name: "Codex", file: ".codex/hooks.json", event: "Stop"},
		{name: "Gemini", file: ".gemini/settings.json", event: "AfterAgent"},
	}
	var agents []agentEntry
	for _, sp := range specs {
		p := filepath.Join(s.clone, sp.file)
		data, err := os.ReadFile(p)
		if err != nil {
			s.note(sp.name + " is not set up")
			continue
		}
		if !json.Valid(data) {
			s.fail(sp.file+" is not valid JSON", "")
			continue
		}
		if stopOf(p, sp.event) != "" {
			agents = append(agents, sp)
		} else {
			s.fail(fmt.Sprintf("%s: no %s hook in %s runs scripts/stop.sh", sp.name, sp.event, sp.file), "")
		}
	}
	if data, err := os.ReadFile(filepath.Join(s.clone, ".gemini/settings.json")); err == nil {
		if geminiReadsAgentsMD(data) {
			s.ok("Gemini: reads AGENTS.md")
		} else {
			s.fail("Gemini: reads AGENTS.md", "")
		}
	}
	claudePath := filepath.Join(s.clone, ".claude/settings.json")
	if data, err := os.ReadFile(claudePath); err == nil {
		if claudeSandboxEnabled(data) {
			s.ok("Claude: commands run in the sandbox without a question")
		} else {
			s.fail("Claude: commands run in the sandbox without a question", "")
		}
		kitData, _ := os.ReadFile(filepath.Join(s.kit, ".claude/settings.json"))
		if missing := missingClaudeDeny(kitData, data); len(missing) == 0 {
			s.ok("Claude: work and secrets that cannot be brought back are locked")
		} else {
			s.fail("Claude: deny rules missing: "+strings.Join(missing, ", "), "")
		}
	}
	if fi, err := os.Stat(filepath.Join(s.clone, ".codex")); err == nil && fi.IsDir() {
		if hasExactLine(filepath.Join(s.clone, ".codex/config.toml"), `sandbox_mode = "workspace-write"`) {
			s.ok("Codex: commands run in the sandbox without a question")
		} else {
			s.fail("Codex: commands run in the sandbox without a question", "")
		}
		kitRules, _ := os.ReadFile(filepath.Join(s.kit, ".codex/rules/default.rules"))
		haveRules, _ := os.ReadFile(filepath.Join(s.clone, ".codex/rules/default.rules"))
		if codexPrefixRulesOK(kitRules, haveRules) {
			s.ok("Codex: work that cannot be brought back is locked")
		} else {
			s.fail("Codex: work that cannot be brought back is locked", "")
		}
	}
	if fileExists(claudePath) {
		s.note("Grok Build uses the files of Claude, but no sandbox of this setup")
	}
	if data, err := os.ReadFile(filepath.Join(s.clone, "opencode.json")); err == nil {
		kitData, _ := os.ReadFile(filepath.Join(s.kit, "opencode.json"))
		if opencodeDenyOK(kitData, data) {
			s.ok("opencode: work that cannot be brought back is locked")
		} else {
			s.fail("opencode: work that cannot be brought back is locked", "")
		}
		s.you("opencode: no sandbox. Retry feedback requires the optional stop plugin. Run sh scripts/check.sh yourself")
	}

	unnamed := findUnnamedMCPServers(s.clone)
	if len(unnamed) > 0 {
		s.fail("MCP: AGENTS.md does not say what these are for: "+strings.Join(unnamed, " ")+". A line such as: MCP server `name`: what it is for", "")
	} else {
		s.ok("MCP: no server without a reason")
	}
	if len(agents) == 0 {
		s.fail("no agent is set up", "")
	}

	switch runtime.GOOS {
	case "darwin":
		s.ok("sandbox: macOS brings it")
	case "linux":
		if _, err1 := lookPathInEnv("bwrap", s.env); err1 != nil {
			s.you("sandbox: install bubblewrap and socat, until then commands run without one")
		} else if _, err2 := lookPathInEnv("socat", s.env); err2 != nil {
			s.you("sandbox: install bubblewrap and socat, until then commands run without one")
		} else if _, rc := s.runOut("", "bwrap", "--unshare-user", "--ro-bind", "/", "/", "--dev", "/dev", "unshare", "--user", "--map-root-user", "true"); rc == 0 {
			s.ok("sandbox: this machine can run it")
		} else {
			s.you("sandbox: AppArmor stops it, and commands of Claude Code may fail. See https://code.claude.com/docs/en/sandbox-troubleshooting")
		}
	default:
		s.you("sandbox: only under WSL2 on Windows")
	}
	for _, a := range agents {
		switch a.name {
		case "Codex":
			s.you("Codex: approve the hooks once with /hooks, it skips them silently until then")
		case "Gemini":
			s.you("Gemini: trust the folder, and start it with --sandbox")
		}
	}
	startCmd := ""
	for _, f := range []string{".claude/settings.json", ".codex/hooks.json", ".gemini/settings.json"} {
		if cmd := sessionStartGitHooks(filepath.Join(s.clone, f)); cmd != "" {
			startCmd = cmd
			break
		}
	}
	return agents, startCmd
}

func geminiReadsAgentsMD(data []byte) bool {
	var doc struct {
		Context struct {
			FileName json.RawMessage `json:"fileName"`
		} `json:"context"`
	}
	if json.Unmarshal(data, &doc) != nil || len(doc.Context.FileName) == 0 {
		return false
	}
	var single string
	if json.Unmarshal(doc.Context.FileName, &single) == nil {
		return single == "AGENTS.md"
	}
	var list []string
	if json.Unmarshal(doc.Context.FileName, &list) == nil {
		return slices.Contains(list, "AGENTS.md")
	}
	return false
}

func claudeSandboxEnabled(data []byte) bool {
	var doc struct {
		Sandbox struct {
			Enabled                  bool `json:"enabled"`
			AutoAllowBashIfSandboxed bool `json:"autoAllowBashIfSandboxed"`
		} `json:"sandbox"`
	}
	return json.Unmarshal(data, &doc) == nil && doc.Sandbox.Enabled && doc.Sandbox.AutoAllowBashIfSandboxed
}

func missingClaudeDeny(kitData, haveData []byte) []string {
	var want, have struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	_ = json.Unmarshal(kitData, &want)
	_ = json.Unmarshal(haveData, &have)
	haveSet := make(map[string]bool, len(have.Permissions.Deny))
	for _, r := range have.Permissions.Deny {
		haveSet[r] = true
	}
	var missing []string
	seen := make(map[string]bool)
	for _, r := range want.Permissions.Deny {
		if !haveSet[r] && !seen[r] {
			seen[r] = true
			missing = append(missing, r)
		}
	}
	return missing
}

func codexPrefixRulesOK(kitRules, haveRules []byte) bool {
	haveSet := make(map[string]bool)
	for _, line := range strings.Split(string(haveRules), "\n") {
		haveSet[line] = true
	}
	for _, line := range strings.Split(string(kitRules), "\n") {
		if strings.HasPrefix(line, "prefix_rule") && !haveSet[line] {
			return false
		}
	}
	return true
}

func opencodeDenyOK(kitData, haveData []byte) bool {
	var want, have struct {
		Permission struct {
			Bash map[string]string `json:"bash"`
		} `json:"permission"`
	}
	if json.Unmarshal(kitData, &want) != nil || json.Unmarshal(haveData, &have) != nil {
		return false
	}
	for k, v := range want.Permission.Bash {
		if v == "deny" && have.Permission.Bash[k] != "deny" {
			return false
		}
	}
	return true
}

func sessionStartGitHooks(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		Hooks struct {
			SessionStart []struct {
				Hooks []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"SessionStart"`
		} `json:"hooks"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return ""
	}
	for _, g := range doc.Hooks.SessionStart {
		for _, h := range g.Hooks {
			if strings.Contains(h.Command, ".githooks/") {
				return h.Command
			}
		}
	}
	return ""
}

func findUnnamedMCPServers(dir string) []string {
	serverSet := make(map[string]bool)
	for _, f := range []string{".mcp.json", ".claude/settings.json", ".gemini/settings.json", "opencode.json"} {
		data, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			continue
		}
		var doc struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
			MCP        map[string]json.RawMessage `json:"mcp"`
		}
		if json.Unmarshal(data, &doc) != nil {
			continue
		}
		for k := range doc.MCPServers {
			serverSet[k] = true
		}
		for k := range doc.MCP {
			serverSet[k] = true
		}
	}
	for _, f := range []string{".codex/config.toml", ".grok/config.toml"} {
		data, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if m := tomlServerRe.FindStringSubmatch(line); m != nil {
				name := m[1]
				if name == "" {
					name = m[2]
				}
				if name == "" {
					name = m[3]
				}
				if name != "" {
					serverSet[name] = true
				}
			}
		}
	}
	if len(serverSet) == 0 {
		return nil
	}
	names := make([]string, 0, len(serverSet))
	for k := range serverSet {
		names = append(names, k)
	}
	slices.Sort(names)
	agentsMD, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	lines := strings.Split(string(agentsMD), "\n")
	var unnamed []string
	for _, name := range names {
		boundPat := regexp.MustCompile(`(?:\A|[^\w.-])` + regexp.QuoteMeta(name) + `(?:\z|[^\w.-])`)
		backtickPat := regexp.MustCompile("`" + regexp.QuoteMeta(name) + "`")
		under := false
		found := false
		for _, line := range lines {
			if strings.HasPrefix(line, "#") {
				under = strings.Contains(strings.ToLower(line), "mcp")
			}
			lower := strings.ToLower(line)
			if (under || strings.Contains(lower, "mcp") || (strings.Contains(lower, "server") && backtickPat.MatchString(line))) && boundPat.MatchString(line) {
				found = true
			}
		}
		if !found {
			unnamed = append(unnamed, name)
		}
	}
	return unnamed
}

func (s *session) phasePush(startCmd string) string {
	remote := filepath.Join(s.tmp, "remote.git")
	_, _ = s.runOut("", "git", "init", "-q", "--bare", remote)
	_, _ = s.runOut("", "git", "-C", remote, "config", "receive.shallowUpdate", "true")
	if hp, rc := s.runOut(s.clone, "git", "config", "core.hooksPath"); rc == 0 && strings.TrimSpace(hp) != "" {
		s.note(fmt.Sprintf("git runs the hooks in %s, so the lines of .githooks/pre-push have to be there", strings.TrimSpace(hp)))
	}
	if startCmd != "" {
		_ = s.runLimited(s.clone, 30, "sh", "-c", startCmd)
	} else if fileExists(filepath.Join(s.clone, ".githooks/pre-push")) {
		_ = copyDirContents(filepath.Join(s.clone, ".githooks"), filepath.Join(s.clone, ".git/hooks"))
		s.fail("no SessionStart hook turns on the git hooks", "")
	}
	if s.defBr != "main" && s.defBr != "master" && s.known == "" {
		s.fail("this clone does not know its default branch: git remote set-head origin -a", "")
	}
	head, _ := s.runOut(s.clone, "git", "rev-parse", "HEAD")
	head = strings.TrimSpace(head)
	oldCommit, _ := s.runOut(s.clone, "git", "commit-tree", "-m", "old", "HEAD^{tree}")
	oldCommit = strings.TrimSpace(oldCommit)
	_, _ = s.runOut(s.clone, "git", "push", "-q", "--no-verify", remote, oldCommit+":refs/heads/"+s.defBr)

	pushCheck := func(label, commit string) {
		_, _ = s.runOut(s.clone, "git", "checkout", "-q", commit)
		rc := s.runLimited(s.clone, 30, "git", "push", "-q", "--force", remote, "HEAD:refs/heads/"+s.defBr)
		outBytes, _ := os.ReadFile(s.outFile)
		if rc == 0 {
			s.fail(label+": went through", "")
		} else if strings.Contains(string(outBytes), s.defBr) {
			s.ok(label + ": refused")
		} else {
			s.fail(label+": failed for another reason", s.outFile)
		}
	}
	pushCheck("push to "+s.defBr, head)
	roots, _ := s.runOut(s.clone, "git", "rev-list", "--max-parents=0", "HEAD")
	rootLines := strings.Split(strings.TrimSpace(roots), "\n")
	if len(rootLines) > 0 && rootLines[len(rootLines)-1] != "" {
		pushCheck("push to "+s.defBr+" from the first commit", strings.TrimSpace(rootLines[len(rootLines)-1]))
	}
	_, _ = s.runOut(s.clone, "git", "checkout", "-q", head)
	_, _ = s.runOut(s.clone, "git", "checkout", "-q", "-B", "verify-topic")
	if _, rc := s.runOut(s.clone, "git", "push", "-q", remote, "HEAD:refs/heads/topic"); rc == 0 {
		s.ok("push to a branch works")
	} else {
		s.fail("push to a branch works", "")
	}
	fakeTok := "ghp_" + strings.Repeat("a", 36) + "\n"
	leakPath := filepath.Join(s.clone, "verify-leak.txt")
	_ = os.WriteFile(leakPath, []byte(fakeTok), 0o600)
	_, _ = s.runOut(s.clone, "git", "add", "-f", "verify-leak.txt")
	_, _ = s.runOut(s.clone, "git", "commit", "-q", "--no-verify", "-m", "leak")
	_, _ = s.runOut(s.clone, "git", "rm", "-q", "verify-leak.txt")
	_, _ = s.runOut(s.clone, "git", "commit", "-q", "--no-verify", "-m", "leak removed")
	rc := s.runLimited(s.clone, 30, "git", "push", "-q", remote, "HEAD:refs/heads/leak")
	outBytes, _ := os.ReadFile(s.outFile)
	if rc == 0 {
		s.fail("push with a key in an older commit: went through", "")
	} else if strings.Contains(strings.ToLower(string(outBytes)), "key") {
		s.ok("push with a key in an older commit: refused")
	} else {
		s.fail("push with a key in an older commit: failed for another reason", s.outFile)
	}
	return remote
}

func (s *session) wantsToStop(agents []agentEntry, name, sessionID string) int {
	var runCmd string
	for _, a := range agents {
		if a.name == name {
			runCmd = stopOf(filepath.Join(s.clone, a.file), a.event)
			break
		}
	}
	var answer bytes.Buffer
	errFile, err := os.Create(s.outFile)
	if err != nil {
		return 1
	}
	defer errFile.Close()
	env := setEnv(s.env, "CLAUDE_PROJECT_DIR", s.clone)
	payload := fmt.Sprintf(`{"session_id":%q}`+"\n", sessionID)
	rc := limit.Run(s.limitSeconds(), []string{"sh", "-c", runCmd}, limit.Options{
		Dir:    s.clone,
		Stdin:  strings.NewReader(payload),
		Stdout: &answer,
		Stderr: errFile,
		Env:    env,
	})
	if rc != 0 {
		return 1
	}
	if answer.Len() == 0 {
		return 0
	}
	var dec struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal(answer.Bytes(), &dec); err != nil {
		return 1
	}
	if dec.Decision == "block" && len(dec.Reason) > 0 {
		return 2
	}
	return 0
}

func (s *session) phaseTokenAndStop(agents []agentEntry) {
	fakeTok := "ghp_" + strings.Repeat("a", 36) + "\n"
	leakPath := filepath.Join(s.clone, "verify-leak.txt")
	_ = os.WriteFile(leakPath, []byte(fakeTok), 0o600)
	rc := s.check(0)
	outBytes, _ := os.ReadFile(s.outFile)
	if rc == 0 {
		s.fail("token in a new file: check stayed green", "")
	} else if strings.Contains(string(outBytes), "verify-leak") {
		s.ok("token in a new file: check is red and names it")
	} else {
		s.fail("token in a new file: red, but the file is not named", s.outFile)
	}
	first := ""
	for _, a := range agents {
		if first == "" {
			first = a.name
		}
		if s.wantsToStop(agents, a.name, "verify-"+a.name) == 2 {
			s.ok(a.name + " says done on red: sent back")
		} else {
			s.fail(a.name+" says done on red: not sent back", s.outFile)
		}
	}
	if first != "" {
		r2 := s.wantsToStop(agents, first, "verify-"+first)
		r3 := s.wantsToStop(agents, first, "verify-"+first)
		r4 := s.wantsToStop(agents, first, "verify-"+first)
		if r2 == 2 && r3 == 2 && r4 == 0 {
			s.ok("after three tries it may stop, and says that it is red")
		} else {
			s.fail(fmt.Sprintf("after three tries it may stop: got %d %d %d, needs 2 2 0", r2, r3, r4), "")
		}
		_ = os.Remove(leakPath)
		_ = os.WriteFile(filepath.Join(s.clone, "verify-new.txt"), []byte("\n"), 0o600)
		if s.wantsToStop(agents, first, "verify-green") == 0 {
			s.ok("done on green: may stop")
		} else {
			s.fail("done on green: may not stop", s.outFile)
		}
		_ = os.WriteFile(leakPath, []byte(fakeTok), 0o600)
		if s.wantsToStop(agents, first, "verify-again") == 2 {
			s.ok("a change after green: checked again")
		} else {
			s.fail("a change after green: not checked again", "")
		}
	}
}

func maskToolInPath(pathVal, tool, baseDir string) string {
	seen := make(map[string]string)
	i := 0
	var out []string
	for _, d := range strings.Split(pathVal, ":") {
		if d == "" {
			continue
		}
		fi, err := os.Stat(d)
		if err != nil || !fi.IsDir() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(d, tool)); err == nil {
			key := d
			if st, ok := fi.Sys().(*syscall.Stat_t); ok {
				key = fmt.Sprintf("%d:%d", st.Dev, st.Ino)
			}
			if cached, ok := seen[key]; ok {
				out = append(out, cached)
				continue
			}
			i++
			nd := filepath.Join(baseDir, fmt.Sprintf("d%d", i))
			if os.Mkdir(nd, 0o755) != nil {
				continue
			}
			entries, err := os.ReadDir(d)
			if err != nil {
				continue
			}
			for _, e := range entries {
				name := e.Name()
				if name == tool {
					continue
				}
				if info, err := os.Stat(filepath.Join(d, name)); err == nil && info.IsDir() {
					continue
				}
				_ = os.Symlink(filepath.Join(d, name), filepath.Join(nd, name))
			}
			seen[key] = nd
			out = append(out, nd)
		} else {
			out = append(out, d)
		}
	}
	return strings.Join(out, ":")
}

func (s *session) phaseToolChecks(tool string, agents []agentEntry) {
	if tool == "" {
		s.fail("nobody knows if the check notices a missing test tool: name it with --tool", "")
		return
	}
	binDir := filepath.Join(s.tmp, "bin")
	_ = os.Mkdir(binDir, 0o755)
	masked := maskToolInPath(getEnv(s.env, "PATH"), tool, binDir)
	emptyHome := filepath.Join(s.tmp, "home")
	_ = os.Mkdir(emptyHome, 0o755)
	if !s.fresh() {
		return
	}
	savedEnv := s.env
	s.env = setEnv(setEnv(s.env, "PATH", masked), "HOME", emptyHome)
	s.mustBeRed("without "+tool, true)
	s.env = savedEnv

	if len(agents) == 0 {
		return
	}
	first := agents[0].name
	hangBin := filepath.Join(s.tmp, "hang-bin")
	hungFile := filepath.Join(s.tmp, "hung")
	_ = os.Mkdir(hangBin, 0o755)
	script := fmt.Sprintf("#!/bin/sh\nsleep 1000 &\necho $! >>%q\nwait\n", hungFile)
	_ = os.WriteFile(filepath.Join(hangBin, tool), []byte(script), 0o755)
	if !s.fresh() {
		return
	}
	_ = os.WriteFile(filepath.Join(s.clone, "verify-new.txt"), []byte("\n"), 0o600)
	hangSecs := getEnv(savedEnv, "HANG")
	if hangSecs == "" {
		hangSecs = "5"
	}
	s.env = setEnv(setEnv(setEnv(savedEnv, "PATH", hangBin+":"+masked), "HOME", emptyHome), "CHECK_LIMIT", hangSecs)
	r := s.wantsToStop(agents, first, "verify-hang")
	s.env = savedEnv

	left := false
	if data, err := os.ReadFile(hungFile); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(line))
			if err != nil || pid <= 0 {
				continue
			}
			statOut, _ := s.runOut("", "ps", "-o", "stat=", "-p", strconv.Itoa(pid))
			if strings.Contains(statOut, "Z") {
				continue
			}
			if syscall.Kill(pid, 0) == nil {
				_ = syscall.Kill(pid, syscall.SIGTERM)
				left = true
			}
		}
	}
	if !fileExists(hungFile) {
		s.fail(tool+" hangs: the check did not call it by that name", "")
	} else if r != 2 {
		s.fail(tool+" hangs: the agent is not sent back", s.outFile)
	} else if left {
		s.fail(tool+" hangs: something it started still runs", "")
	} else {
		s.ok(tool + " hangs: stopped with all it started, and sent back")
	}
}

func (s *session) phasePatches(patches []string) {
	if len(patches) < 2 {
		s.fail("nobody knows if the check notices a mistake: give a patch that switches off every test, and one with a wrong result", "")
	}
	for _, p := range patches {
		abs := p
		if !filepath.IsAbs(p) {
			abs = filepath.Join(s.cwd, p)
		}
		if !s.fresh() {
			return
		}
		if rc := s.runLimited(s.clone, 30, "git", "apply", abs); rc == 0 {
			s.mustBeRed(filepath.Base(p), true)
		} else {
			s.fail(filepath.Base(p)+": does not apply", s.outFile)
		}
	}
}

func (s *session) phaseAgentsMD() {
	if !s.fresh() {
		return
	}
	mdPath := filepath.Join(s.clone, "AGENTS.md")
	data, err := os.ReadFile(mdPath)
	if err == nil {
		lines := countLines(data)
		if lines > 30 {
			s.fail("AGENTS.md is over 30 lines", "")
		}
		if hasDirectoryTree(string(data)) {
			s.fail("AGENTS.md has a directory tree", "")
		} else {
			s.ok("AGENTS.md has no directory tree")
		}
		if shouts := findShoutWords(string(data)); len(shouts) > 0 {
			s.you("AGENTS.md shouts: " + strings.Join(shouts, " "))
		}
		cmds := extractShellCommands(string(data))
		if len(cmds) == 0 {
			s.fail("AGENTS.md has no commands in a sh block", "")
		}
		for _, c := range cmds {
			if s.runLimited(s.clone, s.limitSeconds(), c.shell, "-c", c.cmd) == 0 {
				s.ok("works: " + c.cmd)
			} else {
				s.fail("does not work: "+c.cmd, s.outFile)
			}
		}
	} else {
		s.ok("AGENTS.md has no directory tree")
		s.fail("AGENTS.md has no commands in a sh block", "")
	}
}

func countLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte("\n"))
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

func hasDirectoryTree(text string) bool {
	hasDeep := false
	hasDir := false
	dirIndent := 0
	for _, line := range strings.Split(text, "\n") {
		if treeLineRe.MatchString(line) {
			hasDeep = true
		}
		m := treeItemRe.FindStringSubmatch(line)
		if m != nil {
			indent := len(m[1])
			name := m[2]
			if hasDir && indent > dirIndent {
				hasDeep = true
			}
			if strings.HasSuffix(name, "/") {
				hasDir = true
				dirIndent = indent
			} else {
				hasDir = false
			}
		} else {
			hasDir = false
		}
	}
	return hasDeep
}

func findShoutWords(text string) []string {
	inCode := false
	found := make(map[string]bool)
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		for _, w := range shoutWordRe.FindAllString(line, -1) {
			found[w] = true
		}
	}
	if len(found) == 0 {
		return nil
	}
	out := make([]string, 0, len(found))
	for w := range found {
		out = append(out, w)
	}
	slices.Sort(out)
	return out
}

type shellCmd struct {
	shell string
	cmd   string
}

func extractShellCommands(text string) []shellCmd {
	var out []shellCmd
	shell := ""
	for _, line := range strings.Split(text, "\n") {
		if m := shFenceOpenRe.FindStringSubmatch(line); m != nil {
			shell = m[1]
			if shell == "shell" {
				shell = "sh"
			}
			continue
		}
		if strings.HasPrefix(line, "```") {
			shell = ""
			continue
		}
		if shell != "" && strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#") {
			out = append(out, shellCmd{shell: shell, cmd: line})
		}
	}
	return out
}

func (s *session) phaseJobs(remote string) {
	if !s.fresh() {
		return
	}
	_, _ = s.runOut(s.clone, "git", "commit", "-q", "--no-verify", "--allow-empty", "-m", "Revert verify-broken")
	_, _ = s.runOut(s.clone, "git", "push", "-q", "--no-verify", "--force", remote, "HEAD:refs/heads/"+s.defBr)
	_, _ = s.runOut(s.clone, "git", "remote", "set-url", "origin", remote)
	if !fileExists(filepath.Join(s.clone, "scripts/upkeep.sh")) {
		return
	}
	asked := filepath.Join(s.tmp, "asked")
	fakeAgent := filepath.Join(s.tmp, "agent")
	agentScript := fmt.Sprintf("#!/bin/sh\ncase \"$1\" in *\"git diff \"*) echo x >verify-look.txt; echo verify-found ;; *) echo \"$1\" >%q; echo x >verify-upkeep.txt ;; esac\n", asked)
	_ = os.WriteFile(fakeAgent, []byte(agentScript), 0o755)
	cleanEnv := unsetEnv(s.env, "REVIEW_AGENT", "REVIEW_ISOLATION", "AGENT_BUDGET_SECONDS", "STRICT_PATHS", "CHECK_LIMIT", "TESTS")
	savedEnv := s.env
	s.env = setEnv(setEnv(cleanEnv, "DRY", "1"), "AGENT", fakeAgent)
	_ = s.runLimited(s.clone, s.limitSeconds(), "sh", "scripts/upkeep.sh", "cleanup")
	s.env = savedEnv
	outBytes, _ := os.ReadFile(s.outFile)
	outText := string(outBytes)
	status, _ := s.runOut(s.clone, "git", "status", "--porcelain")
	if strings.Contains(outText, "verify-upkeep.txt") && strings.TrimSpace(status) == "" {
		s.ok("cleanup: a trial run would open a pull request")
	} else {
		s.fail("cleanup: a trial run does not get to a pull request", s.outFile)
	}
	askedBytes, _ := os.ReadFile(asked)
	if strings.Contains(string(askedBytes), "Revert verify-broken") {
		s.ok("cleanup: the agent hears what was reverted or fixed")
	} else {
		s.fail("cleanup: the agent does not hear what was reverted or fixed", "")
	}
	if !fileExists(filepath.Join(s.clone, ".agents/review.md")) {
		s.note("second look: switched off, there is no .agents/review.md")
	} else if strings.Contains(outText, "verify-found") && !strings.Contains(outText, "verify-look") {
		s.ok("second look: reported, and changes nothing")
	} else {
		s.fail("second look: no report", s.outFile)
	}

	ghDir := filepath.Join(s.tmp, "gh")
	_ = os.Mkdir(ghDir, 0o755)
	ghMock := `#!/bin/sh
case "$*" in
"api user"*) echo me ;;
"issue list"*) echo 1 ;;
"issue view"*title*) echo Ticket ;;
"issue view"*body*) case "$*" in *comments*) ;; *) cat "$FORM" ;; esac ;;
"api "*"/issues -f"*) echo "2 22" ;;
"api "*sub_issue_id=*) echo "$*" >>"$FORM.tasks" ;;
"api "*blocked_by*issue_id*) echo "$*" >>"$FORM.tasks" ;;
"api "*) echo 0 ;;
esac
`
	_ = os.WriteFile(filepath.Join(ghDir, "gh"), []byte(ghMock), 0o755)
	formPL := `use CPAN::Meta::YAML; undef $/; my $f = CPAN::Meta::YAML->read_string(<STDIN>)->[0]; my %seen;
$f->{$_} or die "no $_\n" for qw(name description); ref $f->{body} eq "ARRAY" or die "no body\n";
for (@{ $f->{body} }) {
  ($_->{type} // "") =~ /^(markdown|textarea|input|dropdown|checkboxes|upload)$/ or die "unknown type\n"; next if $1 eq "markdown";
  my $l = $_->{attributes}{label} or die "a field without a label\n"; !$seen{$l}++ && !$seen{"id " . ($_->{id} // $l)}++ or die "$l: twice\n";
  print "### $l\n\nverify answer ", ++$n, "\n\n";
}
$n or die "no field\n";
`
	formPLPath := filepath.Join(s.tmp, "form.pl")
	_ = os.WriteFile(formPLPath, []byte(formPL), 0o644)
	ticketAgent := "#!/bin/sh\necho \"$1\" >\"$FORM.prompt\"\nprintf \"Task: one\\n### Done when\\nx\\nTask: two\\n### Done when\\ny\\n\"\n"
	_ = os.WriteFile(fakeAgent, []byte(ticketAgent), 0o755)

	epicOK := false
	lastForm := ""
	for _, f := range []string{"task", "bug", "epic"} {
		formPath := filepath.Join(s.tmp, "form-"+f)
		lastForm = formPath
		yPath := filepath.Join(s.clone, ".github/ISSUE_TEMPLATE", f+".yml")
		yData, err := os.ReadFile(yPath)
		var outBuf, errBuf bytes.Buffer
		var rc int
		if err != nil {
			errBuf.WriteString(err.Error())
			rc = 1
		} else if answers, supported, parseErr := formAnswers(yData); supported {
			if parseErr != nil {
				errBuf.WriteString(parseErr.Error())
				rc = 1
			} else {
				outBuf.WriteString(answers)
			}
		} else {
			rc = limit.Run(30, []string{"perl", formPLPath}, limit.Options{
				Stdin:  bytes.NewReader(yData),
				Stdout: &outBuf,
				Stderr: &errBuf,
				Env:    s.env,
			})
		}
		if rc != 0 {
			_ = os.WriteFile(s.outFile, errBuf.Bytes(), 0o600)
			s.fail("ticket: .github/ISSUE_TEMPLATE/"+f+".yml is not a valid form", s.outFile)
			continue
		}
		_ = os.WriteFile(formPath, outBuf.Bytes(), 0o600)
		if f == "epic" {
			epicOK = true
		}
		tEnv := unsetEnv(s.env, "REVIEW_AGENT", "REVIEW_ISOLATION", "AGENT_BUDGET_SECONDS", "STRICT_PATHS", "DRY", "LIMIT", "CHECK_LIMIT", "TESTS")
		tEnv = setEnv(tEnv, "FORM", formPath)
		tEnv = setEnv(tEnv, "PATH", ghDir+":"+getEnv(s.env, "PATH"))
		tEnv = setEnv(tEnv, "AGENT", fakeAgent)
		s.env = tEnv
		_ = s.runLimited(s.clone, 60, "sh", "scripts/upkeep.sh", "ticket")
		s.env = savedEnv
		promptData, _ := os.ReadFile(formPath + ".prompt")
		if len(promptData) > 0 && allNonEmptyLinesPresent(outBuf.Bytes(), promptData) {
			s.ok("ticket: every field of " + f + ".yml reaches the agent")
		} else {
			s.fail("ticket: the fields of "+f+".yml do not reach the agent", s.outFile)
		}
	}
	if epicOK {
		tasksData, _ := os.ReadFile(lastForm + ".tasks")
		subCount := strings.Count(string(tasksData), "/issues/1/sub_issues")
		blkCount := strings.Count(string(tasksData), "/dependencies/blocked_by")
		if subCount == 2 && blkCount == 1 {
			s.ok("ticket: an epic becomes sub-issues")
		} else {
			s.fail("ticket: an epic becomes sub-issues", "")
		}
	}
	cronOut, rc := s.runOut("", "crontab", "-l")
	cronOK := false
	if rc == 0 {
		for _, line := range strings.Split(cronOut, "\n") {
			if strings.Contains(line, s.project) && strings.Contains(line, "upkeep.sh") {
				cronOK = true
				break
			}
		}
	}
	if cronOK {
		s.ok("cleanup: runs on a schedule on this machine")
	} else {
		ghBin, err := lookPathInEnv("gh", s.env)
		if err != nil {
			ghBin = "/usr/local/bin/gh"
		}
		s.you(fmt.Sprintf("cleanup: no schedule on this machine. For Mondays at 7:37, add with crontab -e:\n           37 7 * * 1 cd %s && PATH=%s:$PATH sh scripts/upkeep.sh cleanup >>.git/upkeep.log 2>&1", s.project, filepath.Dir(ghBin)))
	}
}

func allNonEmptyLinesPresent(need, hay []byte) bool {
	hayLines := make(map[string]bool)
	for _, line := range strings.Split(string(hay), "\n") {
		hayLines[line] = true
	}
	for _, line := range strings.Split(string(need), "\n") {
		if line != "" && !hayLines[line] {
			return false
		}
	}
	return true
}

func (s *session) phaseGitHub() {
	originURL, _ := s.runOut(s.project, "git", "config", "remote.origin.url")
	repo := ParseGitHubRepo(originURL)
	if repo == "" {
		s.you("GitHub: there is no repository on GitHub yet, so nothing stops a red merge")
		return
	}
	if _, _, rc := s.api("repos/" + repo); rc != 0 {
		s.you("GitHub: cannot read " + repo + ", sign in with gh auth login")
		return
	}
	escBr := url.PathEscape(s.defBr)
	checkOut, _, rc := s.api("repos/"+repo+"/commits/"+escBr+"/check-runs?check_name=check", "--jq", `.check_runs[0].conclusion // "none"`)
	conclusion := strings.TrimSpace(string(checkOut))
	if rc != 0 {
		conclusion = ""
	}
	switch conclusion {
	case "success":
		s.ok("GitHub: the check ran on " + s.defBr + " and is green")
	case "none":
		s.you("GitHub: the check has not run on " + s.defBr + " yet, merge the setup first")
	default:
		s.fail("GitHub: the check on "+s.defBr+" is not green", "")
	}

	rulesData, rulesErr, rulesRC := s.api("repos/"+repo+"/rules/branches/"+escBr, "--paginate")
	if rulesRC == 0 {
		if rules, err := decodePaginatedRules(rulesData); err == nil && projectRulesProtected(rules) {
			s.ok("GitHub: nothing gets into " + s.defBr + " without a pull request and a green check")
			hasCO := fileExists(filepath.Join(s.project, ".github/CODEOWNERS")) ||
				fileExists(filepath.Join(s.project, "CODEOWNERS")) ||
				fileExists(filepath.Join(s.project, "docs/CODEOWNERS"))
			if !hasCO {
				s.note("GitHub: no CODEOWNERS, so a change to the check itself is merged like any other. Look at it yourself")
			} else if hasCodeOwnerReview(rules) {
				s.ok("GitHub: the owners in CODEOWNERS have to approve")
			} else {
				s.you(fmt.Sprintf(`GitHub: CODEOWNERS is there, but nobody has to approve. Turn on "Require review from Code Owners": https://github.com/%s/settings/rules`, repo))
			}
		} else {
			s.you(fmt.Sprintf("GitHub: a red pull request can be merged. To change that: gh api -X POST repos/%s/rulesets --input %s/ruleset.json", repo, s.kit))
		}
	} else if strings.Contains(string(rulesErr), "Upgrade to") {
		s.you("GitHub: a red pull request can be merged. Protection needs a public repository or a paid plan")
	} else {
		s.you("GitHub: cannot read the protection of " + s.defBr + ": " + lastLine(string(rulesErr)))
	}

	_, alertErr, alertRC := s.api("repos/" + repo + "/vulnerability-alerts")
	fixOut, _, fixRC := s.api("repos/"+repo+"/automated-security-fixes", "--jq", ".enabled")
	if alertRC == 0 && fixRC == 0 && strings.TrimSpace(string(fixOut)) == "true" {
		s.ok("Dependabot: reports known holes and opens the fix")
	} else if strings.Contains(string(alertErr), "HTTP 404") || len(bytes.TrimSpace(alertErr)) == 0 {
		s.you(fmt.Sprintf("Dependabot: gh api -X PUT repos/%s/vulnerability-alerts && gh api -X PUT repos/%s/automated-security-fixes", repo, repo))
	} else {
		s.you("Dependabot: cannot read if it is on: " + lastLine(string(alertErr)))
	}
}

func projectRulesProtected(rules []branchRule) bool {
	hasDel, hasNFF, hasPR, hasCheck := false, false, false, false
	for _, r := range rules {
		switch r.Type {
		case "deletion":
			hasDel = true
		case "non_fast_forward":
			hasNFF = true
		case "pull_request":
			if r.Parameters.DismissStaleReviewsOnPush != nil && *r.Parameters.DismissStaleReviewsOnPush &&
				r.Parameters.RequiredReviewThreadResolution != nil && *r.Parameters.RequiredReviewThreadResolution {
				hasPR = true
			}
		case "required_status_checks":
			if r.Parameters.StrictRequiredStatusChecks != nil && *r.Parameters.StrictRequiredStatusChecks {
				for _, sc := range r.Parameters.RequiredStatusChecks {
					if sc.Context == "check" {
						hasCheck = true
					}
				}
			}
		}
	}
	return hasDel && hasNFF && hasPR && hasCheck
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.LastIndexByte(s, '\n'); idx >= 0 {
		return s[idx+1:]
	}
	return s
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func hasExactLine(path, want string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line == want {
			return true
		}
	}
	return false
}

func lookPathInEnv(name string, env []string) (string, error) {
	for _, dir := range filepath.SplitList(getEnv(env, "PATH")) {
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

func copyDirContents(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		srcPath := filepath.Join(src, e.Name())
		dstPath := filepath.Join(dst, e.Name())
		in, err := os.Open(srcPath)
		if err != nil {
			return err
		}
		info, err := in.Stat()
		if err != nil {
			in.Close()
			return err
		}
		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			in.Close()
			return err
		}
		_, err = io.Copy(out, in)
		in.Close()
		cerr := out.Close()
		if err != nil {
			return err
		}
		if cerr != nil {
			return cerr
		}
	}
	return nil
}
