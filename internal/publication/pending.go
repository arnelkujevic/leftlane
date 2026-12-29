package publication

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

var shaRe = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// PendingReceipt represents the persisted upkeep-draft-<issue> file (v0.3.0 compatible).
type PendingReceipt struct {
	Previous    string
	Revision    string
	Base        string
	SavedStrict bool
	Body        string
}

// ParsePending parses a pending draft receipt. It accepts both 3-field
// (legacy v0.3.0) and 4-field headers.
func ParsePending(data []byte) (PendingReceipt, error) {
	header, body, hasBody := strings.Cut(string(data), "\n")
	fields := strings.Fields(header)
	if len(fields) < 3 || len(fields) > 4 {
		return PendingReceipt{}, fmt.Errorf("invalid pending receipt header")
	}
	rec := PendingReceipt{
		Previous: fields[0],
		Revision: fields[1],
		Base:     fields[2],
		Body:     body,
	}
	if len(fields) == 4 {
		switch fields[3] {
		case "1":
			rec.SavedStrict = true
		case "0":
			rec.SavedStrict = false
		default:
			return PendingReceipt{}, fmt.Errorf("invalid strict flag %q in pending receipt", fields[3])
		}
	}
	if !hasBody || strings.TrimSpace(body) == "" {
		return PendingReceipt{}, fmt.Errorf("empty pending receipt body")
	}
	return rec, nil
}

// WritePending atomically writes a pending draft receipt with mode 0600.
func WritePending(path string, pid int, rec PendingReceipt) error {
	strict := "0"
	if rec.SavedStrict {
		strict = "1"
	}
	content := fmt.Sprintf("%s %s %s %s\n%s", rec.Previous, rec.Revision, rec.Base, strict, rec.Body)
	tmpPath := fmt.Sprintf("%s.%d", path, pid)
	if err := os.WriteFile(tmpPath, []byte(content), 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// ReconcileOutcome describes the reconciliation result for a branch/revision.
type ReconcileOutcome int

const (
	ReconcileNone ReconcileOutcome = iota
	ReconcilePublished
	ReconcileAmbiguous
)

// ReconcileResult holds the outcome and matched PR number (when ReconcilePublished).
type ReconcileResult struct {
	Outcome  ReconcileOutcome
	PRNumber int
}

type prEntry struct {
	Number json.RawMessage `json:"number"`
	State  string          `json:"state"`
	Head   struct {
		Ref  string          `json:"ref"`
		SHA  string          `json:"sha"`
		Repo struct {
			ID json.RawMessage `json:"id"`
		} `json:"repo"`
	} `json:"head"`
	Base struct {
		Repo struct {
			ID json.RawMessage `json:"id"`
		} `json:"repo"`
	} `json:"base"`
}

func isJSONNumber(raw json.RawMessage) (string, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] == '"' || bytes.Equal(t, []byte("null")) || bytes.Equal(t, []byte("true")) || bytes.Equal(t, []byte("false")) {
		return "", false
	}
	var n json.Number
	dec := json.NewDecoder(bytes.NewReader(t))
	dec.UseNumber()
	if err := dec.Decode(&n); err != nil {
		return "", false
	}
	return n.String(), true
}

func parseJSONInt(raw json.RawMessage) (int, bool) {
	s, ok := isJSONNumber(raw)
	if !ok {
		return 0, false
	}
	var n int
	if err := json.Unmarshal([]byte(s), &n); err != nil {
		return 0, false
	}
	return n, true
}

// ReconcileDraftHistory strictly decodes all concatenated JSON array pages
// returned by `gh api repos/{owner}/{repo}/pulls?state=all&head={owner}:<branch>&per_page=100 --paginate`.
// Any invalid page, mismatched repo/branch, invalid SHA, or open PR with a
// different SHA fails closed.
func ReconcileDraftHistory(pagesJSON []byte, branch, revision string) (ReconcileResult, error) {
	if branch == "" || !shaRe.MatchString(revision) {
		return ReconcileResult{Outcome: ReconcileAmbiguous}, fmt.Errorf("invalid branch or revision")
	}
	dec := json.NewDecoder(bytes.NewReader(pagesJSON))
	var all []prEntry
	pages := 0
	for {
		var raw json.RawMessage
		err := dec.Decode(&raw)
		if err == io.EOF {
			break
		}
		if err != nil {
			return ReconcileResult{Outcome: ReconcileAmbiguous}, fmt.Errorf("invalid paginated PR JSON: %w", err)
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '[' {
			return ReconcileResult{Outcome: ReconcileAmbiguous}, fmt.Errorf("expected JSON array page")
		}
		var page []prEntry
		if err := json.Unmarshal(trimmed, &page); err != nil {
			return ReconcileResult{Outcome: ReconcileAmbiguous}, fmt.Errorf("invalid PR page: %w", err)
		}
		pages++
		all = append(all, page...)
	}
	if pages == 0 {
		return ReconcileResult{Outcome: ReconcileAmbiguous}, fmt.Errorf("no PR pages returned")
	}

	hasOpen := false
	for _, pr := range all {
		headID, hok := isJSONNumber(pr.Head.Repo.ID)
		baseID, bok := isJSONNumber(pr.Base.Repo.ID)
		prNum, nok := parseJSONInt(pr.Number)
		if pr.Head.Ref != branch || !hok || !bok || headID != baseID || !shaRe.MatchString(pr.Head.SHA) || !nok {
			return ReconcileResult{Outcome: ReconcileAmbiguous}, fmt.Errorf("unexpected pull request record for %s", branch)
		}
		if pr.State != "open" && pr.State != "closed" {
			return ReconcileResult{Outcome: ReconcileAmbiguous}, fmt.Errorf("unexpected pull request state %q", pr.State)
		}
		if pr.Head.SHA == revision {
			return ReconcileResult{Outcome: ReconcilePublished, PRNumber: prNum}, nil
		}
		if pr.State == "open" {
			hasOpen = true
		}
	}
	if hasOpen {
		return ReconcileResult{Outcome: ReconcileAmbiguous}, fmt.Errorf("open pull request exists for %s at a different revision", branch)
	}
	return ReconcileResult{Outcome: ReconcileNone}, nil
}
