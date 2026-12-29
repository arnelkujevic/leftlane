package ticket

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// IssueSummary holds the metadata required to decide whether an issue can be taken.
type IssueSummary struct {
	Number         int
	State          string
	Author         string
	CommentsJSONL  []byte // newline-delimited JSON strings of owner comments
	SubIssuesTotal int
	BlockedBy      int
}

// Client abstracts GitHub queries used during ticket selection.
type Client interface {
	ListOpenIssues(owner string, limit int) ([]int, error)
	GetIssueStatus(issue int) (state, author string, err error)
	HasOpenPR(headBranch string) (bool, error)
	ListOwnerCommentsJSONL(issue int, owner string) ([]byte, error)
	GetDependencies(issue int) (subIssuesTotal, blockedBy int, err error)
}

// SelectOptions configures Select.
type SelectOptions struct {
	Owner        string
	Requested    int    // 0 means queue mode
	GitDir       string // optional: checks upkeep-split-<N> in queue mode
	Client       Client
	AcquireLock  func(issue int) (locked bool, err error) // optional
	HasSplitDir  func(issue int) bool                     // optional override for tests
	MaxQueueSize int                                      // defaults to 200
}

// SelectResult reports the chosen ticket (Number > 0) or the skip reason.
type SelectResult struct {
	Number       int
	CommentsJSON []byte
	Reason       string // non-empty when Requested != 0 and skipped
	ResumingEpic bool
}

// Select picks the next eligible issue matching scripts/upkeep.sh rules:
// owner filter, explicit issue mode, open draft PR exclusion, pending
// "Question:" author comment exclusion, parent/sub-issue exclusion, and
// blocked-by dependency exclusion.
func Select(opts SelectOptions) (SelectResult, error) {
	if opts.Owner == "" {
		return SelectResult{}, fmt.Errorf("owner login is required")
	}
	if opts.Client == nil {
		return SelectResult{}, fmt.Errorf("client is required")
	}
	maxQueue := opts.MaxQueueSize
	if maxQueue <= 0 {
		maxQueue = 200
	}
	skip := func(num int, reason string) SelectResult {
		return SelectResult{Number: 0, Reason: fmt.Sprintf("#%d: %s", num, reason)}
	}
	hasSplit := opts.HasSplitDir
	if hasSplit == nil {
		hasSplit = func(num int) bool {
			if opts.GitDir == "" {
				return false
			}
			fi, err := os.Stat(filepath.Join(opts.GitDir, fmt.Sprintf("upkeep-split-%d", num)))
			return err == nil && fi.IsDir()
		}
	}

	var candidates []int
	if opts.Requested > 0 {
		state, author, err := opts.Client.GetIssueStatus(opts.Requested)
		if err != nil {
			return SelectResult{}, err
		}
		if state != "OPEN" {
			return skip(opts.Requested, "closed"), nil
		}
		if author != opts.Owner {
			return skip(opts.Requested, "not mine"), nil
		}
		candidates = []int{opts.Requested}
	} else {
		ids, err := opts.Client.ListOpenIssues(opts.Owner, maxQueue)
		if err != nil {
			return SelectResult{}, err
		}
		candidates = slices.Clone(ids)
		slices.Sort(candidates)
	}

	for _, num := range candidates {
		openPR, err := opts.Client.HasOpenPR(fmt.Sprintf("ticket/%d", num))
		if err != nil {
			return SelectResult{}, err
		}
		if openPR {
			if opts.Requested > 0 {
				return skip(num, "already has an open pull request"), nil
			}
			continue
		}
		comments, err := opts.Client.ListOwnerCommentsJSONL(num, opts.Owner)
		if err != nil {
			return SelectResult{}, fmt.Errorf("cannot read comments on issue #%d: %w", num, err)
		}
		pending, err := HasPendingQuestion(comments)
		if err != nil {
			return SelectResult{}, fmt.Errorf("cannot read comments on issue #%d: %w", num, err)
		}
		if pending {
			if opts.Requested > 0 {
				return skip(num, "waiting for my answer"), nil
			}
			continue
		}
		subTotal, blockedBy, err := opts.Client.GetDependencies(num)
		if err != nil {
			return SelectResult{}, err
		}
		resumingSplit := opts.Requested == 0 && hasSplit(num)
		if !resumingSplit {
			if subTotal != 0 {
				if opts.Requested > 0 {
					return skip(num, "has sub-issues"), nil
				}
				continue
			}
			if blockedBy != 0 {
				if opts.Requested > 0 {
					return skip(num, "blocked"), nil
				}
				continue
			}
		}
		if opts.AcquireLock != nil {
			locked, err := opts.AcquireLock(num)
			if err != nil {
				return SelectResult{}, err
			}
			if locked {
				if opts.Requested > 0 {
					return skip(num, "locked by another run"), nil
				}
				continue
			}
		}
		return SelectResult{
			Number:       num,
			CommentsJSON: comments,
			ResumingEpic: resumingSplit,
		}, nil
	}
	return SelectResult{}, nil
}

// ParseChangedPathsFromDiff parses `git diff --no-renames --name-only -z` output
// and returns matching protected paths. Both sides of any rename appear as
// separate entries under `--no-renames`.
func ParseChangedPathsFromDiff(body, diffNUL []byte) ([]string, error) {
	return MatchProtectedPaths(body, ParseNULPaths(diffNUL))
}

// FormatMatchedPaths formats matched protected paths identically to upkeep.sh.
func FormatMatchedPaths(paths []string) string {
	return strings.Join(paths, " ")
}
