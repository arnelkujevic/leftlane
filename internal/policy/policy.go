package policy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const source = "scripts/policy.json"
const fix = "Fix: sh scripts/render-policy.sh --write"

type policy struct {
	Files, Directories []string
	Tests, Key         string
	Seconds            struct{ Suite, Stop, Hook, Check, Agent, Checks, CI int }
	Deny               []json.RawMessage
	rules              []string
}

func parse(data []byte) (*policy, error) {
	var p policy
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	s := p.Seconds
	if s.Suite <= 0 || s.Stop <= s.Suite || s.Hook <= s.Stop || s.Hook > math.MaxInt/1000 ||
		s.Check <= 0 || s.Agent <= 0 || s.Checks <= 0 || s.CI <= 0 || s.CI%60 != 0 {
		return nil, fmt.Errorf("use positive whole seconds, suite < stop < hook and whole minutes for CI")
	}
	if len(p.Files) == 0 || len(p.Directories) == 0 || len(p.Deny) == 0 {
		return nil, fmt.Errorf("expected nonempty files, directories and deny lists")
	}
	valid := regexp.MustCompile(`^[\w./-]+$`)
	for _, name := range p.paths() {
		if !valid.MatchString(name) || path.Clean(name) != name || path.IsAbs(name) ||
			name == "." || name == ".." || strings.HasPrefix(name, "../") {
			return nil, fmt.Errorf("bad gate path %q", name)
		}
	}
	// Keep the Perl lookahead verbatim. Go's regexp syntax cannot express it.
	for _, pattern := range []string{p.Tests, p.Key} {
		if pattern == "" || strings.ContainsAny(pattern, "'\r\n\x00") {
			return nil, fmt.Errorf("expected a single shell-quoted pattern")
		}
	}
	if strings.Contains(p.Key, "/") {
		return nil, fmt.Errorf("unexpected key pattern delimiter")
	}
	for _, raw := range p.Deny {
		var rule string
		if json.Unmarshal(raw, &rule) == nil && strings.TrimSpace(rule) != "" {
			p.rules = append(p.rules, rule)
			continue
		}
		var group struct{ Git []string }
		if json.Unmarshal(raw, &group) != nil || len(group.Git) == 0 {
			return nil, fmt.Errorf("expected a deny rule or nonempty git list")
		}
		for _, prefix := range []string{"git ", "git -C * "} {
			for _, cmd := range group.Git {
				if strings.TrimSpace(cmd) == "" {
					return nil, fmt.Errorf("empty git rule")
				}
				p.rules = append(p.rules, prefix+cmd)
			}
		}
	}
	return &p, nil
}

func (p *policy) paths() []string {
	return slices.Concat(p.Files, p.Directories)
}

type edit struct {
	pattern, value string
	count          int
}

func (p *policy) edits() map[string][]edit {
	choices := func(paths []string) string { return strings.ReplaceAll(strings.Join(paths, "|"), ".", `\.`) }
	gate := edit{`grep -E '(\^\([^'\n]+)'`, "^((" + choices(p.Files) + ")$|(" + choices(p.Directories) + ")/)", 1}
	tests := edit{`(?m)^tests=\$\{TESTS:-'([^'\n]+)'`, p.Tests, 1}
	key := edit{`if \(/([^/\n]+)/\) \{`, p.Key, 1}
	s := p.Seconds
	locks := `(?m)^  locks=\$\(git diff --name-only "\$onto\.\.\.\$head" -- (.+) \| paste`
	return map[string][]edit{
		"scripts/stop.sh": {gate, {`CHECK_LIMIT:-(\d+)`, strconv.Itoa(s.Stop), 1}},
		"scripts/upkeep.sh": {
			gate, tests,
			{`CHECK_LIMIT:-(\d+)`, strconv.Itoa(s.Check), 2},
			{`\bLIMIT:-(\d+)`, strconv.Itoa(s.Agent), 3},
		},
		"scripts/land.sh": {
			tests, {locks, strings.Join(p.paths(), " "), 1},
			{`\bLIMIT:-(\d+)`, strconv.Itoa(s.Check), 2},
			{`CHECKS:-(\d+)`, strconv.Itoa(s.Checks), 2},
		},
		"scripts/check.sh":            {key, {`perl scripts/limit (\d+) sh "tests/`, strconv.Itoa(s.Suite), 1}},
		".githooks/pre-push":          {key},
		".github/workflows/check.yml": {{`timeout-minutes: (\d+)`, strconv.Itoa(s.CI / 60), 1}},
		".claude/settings.json":       nil, "opencode.json": nil, ".codex/hooks.json": nil, ".gemini/settings.json": nil,
	}
}

func read(name string) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: expected an ordinary file", name)
	}
	return os.ReadFile(name)
}

// Render checks every target before writing any changes.
func Render(write bool, out io.Writer) error {
	data, err := read(source)
	if err != nil {
		return err
	}
	p, err := parse(data)
	if err != nil {
		return fmt.Errorf("%s: %w. Correct the source, then %s", source, err, fix)
	}
	targets := p.edits()
	changed := map[string][]byte{}
	for _, name := range slices.Sorted(maps.Keys(targets)) {
		original, err := read(name)
		if err != nil {
			return err
		}
		data := bytes.Clone(original)
		if targets[name] == nil {
			data, err = p.settings(name, data)
			if err != nil {
				return fmt.Errorf("%s: %w. Correct the settings, then %s", name, err, fix)
			}
		}
		for _, e := range targets[name] {
			matches := regexp.MustCompile(e.pattern).FindAllSubmatchIndex(data, -1)
			if len(matches) != e.count {
				return fmt.Errorf("%s: expected %d matches for %s, got %d", name, e.count, e.pattern, len(matches))
			}
			for _, m := range slices.Backward(matches) {
				data = slices.Replace(data, m[2], m[3], []byte(e.value)...)
			}
		}
		if !bytes.Equal(data, original) {
			changed[name] = data
		}
	}
	for _, name := range slices.Sorted(maps.Keys(changed)) {
		if !write {
			fmt.Fprintf(out, "%s differs from %s. %s\n", name, source, fix)
		} else if err := os.WriteFile(name, changed[name], 0600); err != nil {
			return err
		}
	}
	if !write && len(changed) > 0 {
		return fmt.Errorf("policy mismatch")
	}
	return nil
}

// HookConfig exposes the subset of policy.json used by stop and pre-push hooks.
type HookConfig struct {
	Files       []string
	Directories []string
	Key         string
	StopSeconds int
}

// LoadHookConfig reads and validates scripts/policy.json from path.
func LoadHookConfig(path string) (HookConfig, error) {
	data, err := read(path)
	if err != nil {
		return HookConfig{}, err
	}
	p, err := parse(data)
	if err != nil {
		return HookConfig{}, err
	}
	return HookConfig{
		Files:       slices.Clone(p.Files),
		Directories: slices.Clone(p.Directories),
		Key:         p.Key,
		StopSeconds: p.Seconds.Stop,
	}, nil
}
