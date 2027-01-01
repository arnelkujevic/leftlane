package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/arnelkujevic/leftlane/internal/runner"
)

func runRunner(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: leftlane runner <preflight|has-important|important-findings|review-verdict|runs> [arg]")
		return 2
	}
	switch args[0] {
	case "preflight":
		if len(args) > 2 {
			fmt.Fprintln(stderr, "runner preflight accepts at most one wrapper path")
			return 2
		}
		target := os.Getenv("REVIEW_AGENT")
		if len(args) == 2 {
			target = args[1]
		}
		code, label := runner.Preflight(target, os.Environ())
		fmt.Fprintln(stdout, label)
		return code
	case "has-important":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: leftlane runner has-important FILE")
			return 2
		}
		data, err := os.ReadFile(args[1])
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		verdict, err := parseFindingVerdict(data)
		if err != nil {
			writeReviewFailure(stderr, err)
			return 2
		}
		for _, finding := range verdict.Findings {
			if finding.Severity == "important" {
				return 0
			}
		}
		return 1
	case "important-findings":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: leftlane runner important-findings FILE")
			return 2
		}
		data, err := os.ReadFile(args[1])
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		verdict, err := parseFindingVerdict(data)
		if err != nil {
			writeReviewFailure(stderr, err)
			return 2
		}
		findings := make([]runner.ReviewFinding, 0, len(verdict.Findings))
		for _, finding := range verdict.Findings {
			if finding.Severity == "important" {
				findings = append(findings, finding)
			}
		}
		if formatted := runner.FormatImportantFindings(findings); formatted != "" {
			if _, err := io.WriteString(stdout, formatted+"\n"); err != nil {
				writeReviewFailure(stderr, err)
				return 1
			}
		}
		return 0
	case "review-verdict":
		if len(args) != 2 {
			_, _ = fmt.Fprintln(stderr, "usage: leftlane runner review-verdict FILE")
			return 2
		}
		data, err := os.ReadFile(args[1])
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "review failed: read verdict: %v\n", err)
			return 1
		}
		verdict, err := runner.ParseReviewVerdict(data)
		if err != nil {
			writeReviewFailure(stderr, err)
			return 1
		}
		if err := json.NewEncoder(stdout).Encode(verdict); err != nil {
			writeReviewFailure(stderr, err)
			return 1
		}
		return 0
	case "runs":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: leftlane runner runs FILE")
			return 2
		}
		summary, err := runner.SummarizeReceipts(args[1])
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		_, _ = io.WriteString(stdout, summary)
		return 0
	default:
		fmt.Fprintf(stderr, "runner: unknown subcommand %s\n", args[0])
		return 2
	}
}

func parseFindingVerdict(data []byte) (runner.ReviewVerdict, error) {
	// upkeep.sh adds this exact presentation header before saving the review JSON.
	data = bytes.TrimPrefix(data, []byte("\n## Second look\n\n"))
	return runner.ParseReviewVerdict(data)
}

func writeReviewFailure(stderr io.Writer, err error) {
	_, _ = fmt.Fprintf(stderr, "review failed: %v\n", err)
}
