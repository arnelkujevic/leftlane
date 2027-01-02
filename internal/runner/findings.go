package runner

import (
	"fmt"
	"strings"
)

// FormatImportantFindings returns distinct Important findings as readable repair context.
func FormatImportantFindings(findings []ReviewFinding) string {
	seen := make(map[ReviewFinding]struct{}, len(findings))
	formatted := make([]string, 0, len(findings))
	for _, finding := range findings {
		if finding.Severity != "important" {
			continue
		}
		finding.Path = strings.TrimSpace(finding.Path)
		finding.Message = strings.TrimSpace(finding.Message)
		if finding.Message == "" {
			continue
		}
		if _, ok := seen[finding]; ok {
			continue
		}
		seen[finding] = struct{}{}

		message := finding.Message
		if finding.Path != "" {
			label := finding.Path
			if finding.Line > 0 {
				label = fmt.Sprintf("%s:%d", label, finding.Line)
			}
			message = label + ": " + message
		} else if finding.Line > 0 {
			message = fmt.Sprintf("line %d: %s", finding.Line, message)
		}
		formatted = append(formatted, message)
	}
	return strings.Join(formatted, "\n\n")
}
