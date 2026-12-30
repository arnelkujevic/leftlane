package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type rulesDocument struct {
	Rules []map[string]any `json:"rules"`
}

func ruleset(args []string) {
	require(len(args) == 2, "ruleset requires operation and source")
	var doc rulesDocument
	data := read(args[1])
	rulesErr := json.Unmarshal(data, &doc)
	rules := doc.Rules
	if rulesErr != nil || rules == nil {
		require(json.Unmarshal(data, &rules) == nil, "invalid ruleset JSON")
	}
	for _, rule := range rules {
		params, _ := rule["parameters"].(map[string]any)
		switch args[0] {
		case "base":
			rule["ruleset_id"] = float64(7)
			if rule["type"] == "pull_request" {
				params["required_approving_review_count"] = float64(2)
				params["require_code_owner_review"] = true
			}
		case "approval-zero":
			if rule["type"] == "pull_request" {
				params["required_approving_review_count"] = float64(0)
			}
		case "no-stale":
			if rule["type"] == "pull_request" {
				params["dismiss_stale_reviews_on_push"] = false
			}
		case "no-thread":
			if rule["type"] == "pull_request" {
				params["required_review_thread_resolution"] = false
			}
		case "no-strict":
			if rule["type"] == "required_status_checks" {
				params["strict_required_status_checks_policy"] = false
			}
		case "owners-on", "owners-off":
			if rule["type"] == "pull_request" {
				params["require_code_owner_review"] = args[0] == "owners-on"
			}
		case "plain":
		case "without-check":
			if rule["type"] == "required_status_checks" {
				rule["type"] = ""
			}
		case "without-pr":
			if rule["type"] == "pull_request" {
				rule["type"] = ""
			}
		case "without-deletion":
			if rule["type"] == "deletion" {
				rule["type"] = ""
			}
		case "without-nff":
			if rule["type"] == "non_fast_forward" {
				rule["type"] = ""
			}
		default:
			require(false, "unknown ruleset operation")
		}
	}
	if strings.HasPrefix(args[0], "without-") {
		filtered := rules[:0]
		for _, rule := range rules {
			if rule["type"] != "" {
				filtered = append(filtered, rule)
			}
		}
		rules = filtered
	}
	data, err := json.MarshalIndent(rules, "", "  ")
	require(err == nil, "encode rules")
	fmt.Println(string(data))
}

func jsonEdit(args []string) {
	require(len(args) >= 2, "json-edit requires operation and path")
	path := args[len(args)-1]
	data := read(path)
	var root map[string]any
	require(json.Unmarshal(data, &root) == nil, "invalid JSON in "+path)
	get := func(parent map[string]any, key string) map[string]any {
		value, _ := parent[key].(map[string]any)
		if value == nil {
			value = map[string]any{}
			parent[key] = value
		}
		return value
	}
	switch args[0] {
	case "remove-claude-deny":
		permissions := get(root, "permissions")
		deny, _ := permissions["deny"].([]any)
		target := args[1]
		filtered := deny[:0]
		for _, value := range deny {
			text, _ := value.(string)
			remove := text == "Bash("+target+")" || target == "*clean*" && strings.Contains(text, "clean") ||
				target == "GROUP" && (text == "Bash(git push --force)" || text == "Bash(git commit -n)" || text == "Bash(sh scripts/land.sh*)")
			if !remove {
				filtered = append(filtered, value)
			}
		}
		permissions["deny"] = filtered
	case "remove-open-deny":
		rules := get(get(root, "permission"), "bash")
		delete(rules, args[1])
	case "set-codex-stop":
		hooks := get(root, "hooks")
		groups, _ := hooks["Stop"].([]any)
		require(len(groups) > 0, "missing Stop hook")
		group, _ := groups[0].(map[string]any)
		entries, _ := group["hooks"].([]any)
		require(len(entries) > 0, "missing stop command")
		entry, _ := entries[0].(map[string]any)
		entry["command"] = args[1]
	case "remove-field":
		delete(root, args[1])
	case "remove-hooks":
		hooks := get(root, "hooks")
		delete(hooks, "Stop")
		delete(hooks, "AfterAgent")
	default:
		require(false, "unknown JSON edit")
	}
	updated, err := json.MarshalIndent(root, "", "  ")
	require(err == nil, "encode JSON")
	require(os.WriteFile(path, append(updated, '\n'), 0600) == nil, "write "+path)
}

func hookCommand(path string) {
	var root map[string]any
	require(json.Unmarshal(read(path), &root) == nil, "invalid hook JSON")
	hooks, _ := root["hooks"].(map[string]any)
	groups, _ := hooks["SessionStart"].([]any)
	require(len(groups) > 0, "missing SessionStart hook")
	group, _ := groups[0].(map[string]any)
	entries, _ := group["hooks"].([]any)
	require(len(entries) > 0, "missing SessionStart command")
	entry, _ := entries[0].(map[string]any)
	command, _ := entry["command"].(string)
	require(command != "", "missing command")
	fmt.Println(command)
}

func duplicateLabel(path string) {
	data := string(read(path))
	lines := strings.Split(data, "\n")
	var first string
	found := 0
	for i, line := range lines {
		if strings.HasPrefix(line, "      label: ") {
			found++
			if found == 1 {
				first = line
			} else if found == 2 {
				lines[i] = first
			}
		}
	}
	require(found >= 2, "missing fields")
	require(os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0600) == nil, "write "+path)
}

func prHistory(args []string) {
	require(len(args) == 2, "pr-history needs state and head SHA")
	data, err := json.Marshal([]map[string]any{{
		"number": float64(81), "state": args[0],
		"head": map[string]any{"ref": "ticket/40", "sha": args[1], "repo": map[string]any{"id": float64(7)}},
		"base": map[string]any{"repo": map[string]any{"id": float64(7)}},
	}})
	require(err == nil, "encode PR history")
	fmt.Println(string(data))
}

func replaceLiteral(args []string) {
	require(len(args) == 3, "replace-literal needs source, replacement and file")
	data, ok := replaceText(read(args[2]), args[0], args[1])
	require(ok, "replacement source not found in "+args[2])
	_, err := os.Stdout.Write(data)
	require(err == nil, "write replacement")
}

func replaceText(data []byte, old, replacement string) ([]byte, bool) {
	text := string(data)
	if !strings.Contains(text, old) {
		return nil, false
	}
	return []byte(strings.Replace(text, old, replacement, 1)), true
}
