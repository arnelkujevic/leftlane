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
	if err := rejectDuplicateKeys(data); err != nil {
		return ReviewVerdict{}, fmt.Errorf("invalid JSON verdict: %w", err)
	}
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

func rejectDuplicateKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	var scan func() error
	scan = func() error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			var keys []string
			for decoder.More() {
				token, err := decoder.Token()
				if err != nil {
					return err
				}
				key, ok := token.(string)
				if !ok {
					return fmt.Errorf("object key is not a string: %v", token)
				}
				if hasCaseFoldedKey(keys, key) {
					return fmt.Errorf("duplicate object key %q", key)
				}
				keys = append(keys, key)
				if err := scan(); err != nil {
					return err
				}
			}
		case '[':
			for decoder.More() {
				if err := scan(); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("unexpected delimiter %q", delim)
		}
		_, err = decoder.Token()
		return err
	}
	if err := scan(); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing data")
		}
		return err
	}
	return nil
}

func hasCaseFoldedKey(keys []string, key string) bool {
	for _, seen := range keys {
		if strings.EqualFold(key, seen) {
			return true
		}
	}
	return false
}
