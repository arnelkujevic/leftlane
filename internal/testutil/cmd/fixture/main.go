// Command fixture builds test inputs and checks replies independently of the production CLI.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func main() {
	switch os.Args[1] {
	case "pr-history":
		prHistory(os.Args[2:])
	case "ruleset":
		ruleset(os.Args[2:])
	case "json-edit":
		jsonEdit(os.Args[2:])
	case "hook-command":
		hookCommand(os.Args[2])
	case "duplicate-label":
		duplicateLabel(os.Args[2])
	case "replace-literal":
		replaceLiteral(os.Args[2:])
	case "comments":
		comments(os.Args[2])
	case "prompt":
		prompt(os.Args[2:])
	case "timestamp":
		timestamp(os.Args[2])
	case "policy":
		policy()
	case "log":
		logSample(os.Args[2])
	case "mockmodel":
		if len(os.Args) < 3 {
			os.Exit(2)
		}
		serveMockModel(os.Args[2], os.Args[3:])
	case "repeat":
		n, err := strconv.Atoi(os.Args[2])
		if err != nil || n < 0 || n > 100000 {
			os.Exit(2)
		}
		fmt.Print(strings.Repeat(os.Args[3], n))
	case "reply":
		if err := checkReply(os.Stdin, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "review-verdict":
		reviewVerdict(os.Args[2:])
	case "denies":
		var settings struct{ Permissions struct{ Deny []string } }
		data, err := os.ReadFile(os.Args[2])
		if err != nil || json.Unmarshal(data, &settings) != nil || !slices.Contains(settings.Permissions.Deny, os.Args[3]) {
			os.Exit(1)
		}
	default:
		os.Exit(2)
	}
}

func reviewVerdict(args []string) {
	if len(args) != 2 {
		os.Exit(2)
	}
	findings := []map[string]string{}
	if args[0] != "clean" {
		findings = append(findings, map[string]string{"severity": args[0], "message": args[1]})
	}
	if err := json.NewEncoder(os.Stdout).Encode(struct {
		Findings []map[string]string `json:"findings"`
	}{findings}); err != nil {
		os.Exit(1)
	}
}

func checkReply(r io.Reader, args []string) error {
	flags := flag.NewFlagSet("reply", flag.ContinueOnError)
	block := flags.Bool("block", false, "require a blocking decision")
	allow := flags.Bool("allow", false, "require a null or absent decision")
	message := flags.Bool("message", false, "check systemMessage instead of reason")
	maxBytes := flags.Int("max", 0, "maximum bytes")
	minBytes := flags.Int("min", 0, "minimum bytes")
	exclude := flags.String("exclude", "", "forbidden text")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var reply struct {
		Decision              *string
		Reason, SystemMessage string
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if !utf8.Valid(data) || json.Unmarshal(data, &reply) != nil {
		return fmt.Errorf("invalid reply")
	}
	if *block && (reply.Decision == nil || *reply.Decision != "block") || *allow && reply.Decision != nil {
		return fmt.Errorf("unexpected decision")
	}
	text := reply.Reason
	if *message {
		text = reply.SystemMessage
	}
	if len(text) < *minBytes || *maxBytes > 0 && len(text) > *maxBytes {
		return fmt.Errorf("unexpected length %d", len(text))
	}
	if *exclude != "" && strings.Contains(text, *exclude) {
		return fmt.Errorf("unexpected text")
	}
	for _, part := range flags.Args() {
		if !strings.Contains(text, part) {
			return fmt.Errorf("missing %q", part)
		}
	}
	return nil
}
