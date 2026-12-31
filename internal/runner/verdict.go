package runner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// ReviewVerdict is the JSON contract returned by the independent reviewer.
// An empty findings array is a clean review; missing or invalid data is not.
type ReviewVerdict struct {
	Findings []ReviewFinding `json:"findings"`
}

// ReviewFinding describes one finding without inferring severity from prose.
type ReviewFinding struct {
	Severity string `json:"severity"`
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	Message  string `json:"message"`
}

// ParseReviewVerdict accepts only a complete JSON verdict with a findings list.
func ParseReviewVerdict(data []byte) (ReviewVerdict, error) {
	var verdict ReviewVerdict
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&verdict); err != nil {
		return ReviewVerdict{}, fmt.Errorf("invalid JSON verdict: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return ReviewVerdict{}, fmt.Errorf("invalid JSON verdict: trailing data")
		}
		return ReviewVerdict{}, fmt.Errorf("invalid JSON verdict: %w", err)
	}
	if verdict.Findings == nil {
		return ReviewVerdict{}, fmt.Errorf("invalid JSON verdict: findings must be an array")
	}
	for i, finding := range verdict.Findings {
		if finding.Severity != "important" && finding.Severity != "nit" && finding.Severity != "pre-existing" {
			return ReviewVerdict{}, fmt.Errorf("invalid JSON verdict: finding %d has unknown severity %q", i+1, finding.Severity)
		}
		if strings.TrimSpace(finding.Message) == "" {
			return ReviewVerdict{}, fmt.Errorf("invalid JSON verdict: finding %d has no message", i+1)
		}
		if finding.Line < 0 {
			return ReviewVerdict{}, fmt.Errorf("invalid JSON verdict: finding %d has a negative line", i+1)
		}
	}
	return verdict, nil
}
