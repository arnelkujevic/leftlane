package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
)

func require(ok bool, detail string) {
	if !ok {
		fmt.Fprintln(os.Stderr, "WRONG", detail)
		os.Exit(1)
	}
}

func read(path string) []byte {
	data, err := os.ReadFile(path)
	require(err == nil, "read "+path)
	return data
}

func edit(path, pattern, replacement string) {
	old := read(path)
	next := regexp.MustCompile("(?m)"+pattern).ReplaceAll(old, []byte(replacement))
	require(!bytes.Equal(old, next), "fault did not change "+path)
	require(os.WriteFile(path, next, 0600) == nil, "write "+path)
}

func run(mode string, success bool) string {
	data, err := exec.Command("./leftlane", "policy", mode).CombinedOutput()
	require((err == nil) == success, mode+": "+string(data))
	return string(data)
}

func stale(files ...string) {
	report := strings.Split(run("--check", false), "\n")
	for _, file := range files {
		require(slices.Contains(report, file+" differs from scripts/policy.json. Fix: sh scripts/render-policy.sh --write"), "missed "+file)
		fmt.Println("ok    names the stale rule in " + file + " and how to fix it")
	}
	run("--write", true)
	run("--check", true)
}

const claude = ".claude/settings.json"
const openCode = "opencode.json"
const gemini = ".gemini/settings.json"
const config = "scripts/policy.json"

func decode(path string, dst any) {
	require(json.Unmarshal(read(path), dst) == nil, "invalid JSON in "+path)
}

// Compare the actual key sequence, since a map loses rule precedence.
func rules() ([]string, map[string]string) {
	var doc struct {
		Permission struct{ Bash json.RawMessage }
	}
	decode(openCode, &doc)
	d := json.NewDecoder(bytes.NewReader(doc.Permission.Bash))
	tok, err := d.Token()
	require(err == nil && tok == json.Delim('{'), "missing bash rules")
	var keys []string
	values := map[string]string{}
	for d.More() {
		key, err := d.Token()
		require(err == nil, "invalid bash rule")
		var value string
		require(d.Decode(&value) == nil, "invalid bash permission")
		keys = append(keys, key.(string))
		values[key.(string)] = value
	}
	return keys, values
}

func deadline(path, event string, want int) {
	var doc struct {
		Hooks map[string][]struct{ Hooks []struct{ Timeout int } }
	}
	decode(path, &doc)
	groups := doc.Hooks[event]
	require(len(groups) > 0 && len(groups[0].Hooks) > 0 && groups[0].Hooks[0].Timeout == want, "wrong deadline in "+path)
}

func policy() {
	// Restore the lock list and order from before 9566c79.
	edit("scripts/land.sh", `^(.*locks=.* -- ).*( \| paste.*)$`, `${1}scripts/check.sh scripts/try.sh scripts/stop.sh scripts/limit scripts/agent scripts/land.sh scripts/upkeep.sh .github .githooks .agents .claude .codex .gemini opencode.json AGENTS.md CLAUDE.md CODEOWNERS docs/CODEOWNERS${2}`)
	stale("scripts/land.sh")
	for _, file := range []string{"scripts/check.sh", ".githooks/pre-push"} {
		edit(file, `gh\[opsur\]_`, "ghp_")
	}
	for _, file := range []string{claude, openCode} {
		edit(file, `^.*git -C \* .*\n`, "")
	}
	stale(".githooks/pre-push", "scripts/check.sh", claude, openCode)
	edit("scripts/stop.sh", `^(.*grep -E.*)REVIEW`, "${1}OLD")
	edit("scripts/upkeep.sh", `^(tests=.*?)test_`, "${1}old_")
	edit(".github/workflows/check.yml", `timeout-minutes: \d+`, "timeout-minutes: 1")
	edit(gemini, `"timeout": \d+`, `"timeout": 1`)
	edit("scripts/stop.sh", `CHECK_LIMIT:-\d+`, "CHECK_LIMIT:-1")
	stale("scripts/stop.sh", "scripts/upkeep.sh", ".github/workflows/check.yml", gemini)

	edit(claude, `"deny":\s*\[`, `"deny": ["Bash(deploy *)",`)
	edit(openCode, `"bash":\s*\{`, `"bash": {"deploy *":"deny",`)
	edit(openCode, `"git -C \* clean \*":\s*"deny"`, `"git -C * clean *":"allow"`)
	before, _ := rules()
	run("--write", true)
	run("--check", true)
	after, values := rules()
	require(slices.Equal(before, after), "OpenCode rule order changed")
	var settings struct{ Permissions struct{ Deny []string } }
	decode(claude, &settings)
	require(slices.Contains(settings.Permissions.Deny, "Bash(deploy *)") && values["deploy *"] == "deny" && values["git -C * clean *"] == "deny", "lost denial")
	fmt.Println("ok    restores required rules and keeps additional restrictions")

	var spec struct{ Seconds struct{ Stop int } }
	decode(config, &spec)
	edit(config, `"hook":\s*\d+`, `"hook": 701`)
	run("--write", true)
	deadline(claude, "Stop", 701)
	deadline(".codex/hooks.json", "Stop", 701)
	deadline(gemini, "AfterAgent", 701000)
	fmt.Println("ok    one hook deadline in seconds and milliseconds")
	edit(config, `"hook": 701`, fmt.Sprintf(`"hook": %d`, spec.Seconds.Stop))
	require(strings.Contains(run("--write", false), "suite < stop < hook"), "hook can expire before stop")
	fmt.Println("ok    refuses a hook deadline with no time to report the result")
}
