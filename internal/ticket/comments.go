// Package ticket implements bounded comment packing, UTF-8-safe issue body
// fitting, protected-path matching (including both sides of renames), and
// owner/dependency-filtered ticket selection.
package ticket

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

const earlierCommentsMarker = "[earlier comments omitted]\n"

// TooLongError indicates that mandatory content or the latest comment exceeds
// the prompt byte budget (caller should exit 3 and ask the issue author).
type TooLongError struct {
	Msg string
}

func (e *TooLongError) Error() string { return e.Msg }

// ParseJSONLines decodes newline-delimited JSON string values (matching
// `jq '.comments[] | select(...) | .body | @json'`). Null decodes to "".
func ParseJSONLines(data []byte) ([]string, error) {
	if len(data) == 0 {
		return nil, nil
	}
	var out []string
	raw := string(data)
	for _, line := range strings.Split(raw, "\n") {
		if line == "" {
			continue
		}
		var arr []*string
		if err := json.Unmarshal([]byte("["+line+"]"), &arr); err != nil || len(arr) != 1 {
			return nil, fmt.Errorf("invalid comment JSON line")
		}
		if arr[0] == nil {
			out = append(out, "")
		} else {
			out = append(out, *arr[0])
		}
	}
	return out, nil
}

// HasPendingQuestion reports whether the last author comment starts with "Question:".
func HasPendingQuestion(rawJSONLines []byte) (bool, error) {
	comments, err := ParseJSONLines(rawJSONLines)
	if err != nil {
		return false, err
	}
	if len(comments) == 0 {
		return false, nil
	}
	return strings.HasPrefix(comments[len(comments)-1], "Question:"), nil
}

// PackComments keeps the newest author comments that fit within budget bytes.
// If the latest comment alone (plus the omission marker when earlier comments
// exist) exceeds budget, it returns *TooLongError.
func PackComments(rawJSONLines []byte, budget, issue int, role string) (string, error) {
	if budget < 0 {
		return "", fmt.Errorf("invalid budget %d", budget)
	}
	comments, err := ParseJSONLines(rawJSONLines)
	if err != nil {
		return "", err
	}
	if len(comments) == 0 {
		return "", nil
	}
	all := strings.Join(comments, "\n")
	if len(all) <= budget {
		return all, nil
	}
	last := comments[len(comments)-1]
	if len(comments) == 1 {
		return "", &TooLongError{
			Msg: fmt.Sprintf("latest comment on issue #%d is too large for the %s prompt (%d bytes, limit %d)", issue, role, len(last), budget),
		}
	}
	avail := budget - len(earlierCommentsMarker)
	if len(last) > avail {
		need := len(earlierCommentsMarker) + len(last)
		return "", &TooLongError{
			Msg: fmt.Sprintf("latest comment on issue #%d is too large for the %s prompt (%d bytes, limit %d)", issue, role, need, budget),
		}
	}
	kept := []string{last}
	used := len(last)
	for i := len(comments) - 2; i >= 0; i-- {
		add := len(comments[i]) + 1
		if used+add > avail {
			break
		}
		kept = append([]string{comments[i]}, kept...)
		used += add
	}
	return earlierCommentsMarker + strings.Join(kept, "\n"), nil
}

// ParseNULPaths splits NUL-delimited file paths (e.g. `git diff --no-renames --name-only -z`).
func ParseNULPaths(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	parts := bytes.Split(data, []byte{0})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		s := strings.TrimSuffix(string(p), "\n")
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
