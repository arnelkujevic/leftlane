//go:build unix

package publication

import (
	"fmt"
	"os"

	"github.com/arnelkujevic/leftlane/internal/judge"
)

// RemoteClient abstracts remote git and GitHub calls for publication and recovery.
type RemoteClient interface {
	RemoteTip(branch string) (string, error)
	ListDraftHistory(branch string) ([]byte, error)
	IsAncestor(base, revision string) bool
	CheckProtectedPaths(base, revision string) ([]string, error)
	PushBranch(branch, leasePrevious, revision string) error
	CreateDraft(branch, title, body string) (int, error)
}

// PublishOptions configures one idempotent single-publication attempt.
type PublishOptions struct {
	LockPath    string
	Lock        *TicketLock
	PendingPath string
	Branch      string
	Title       string
	Body        string
	Previous    string // "-" when branch does not yet exist
	Verified    judge.Verified
	StrictPaths bool
	Client      RemoteClient
}

// PublishStatus reports the final state of a Publish call.
type PublishStatus string

const (
	StatusCreated          PublishStatus = "created"
	StatusAlreadyPublished PublishStatus = "already_published"
)

// PublishResult summarizes a successful publication or reconciliation.
type PublishResult struct {
	Status   PublishStatus
	PRNumber int
}

// Publish enforces single publication across crashes, restarts, and concurrent
// workers. Any ambiguous remote outcome, scope violation, deleted branch, or
// API failure retains the pending receipt and fails closed.
func Publish(opts PublishOptions) (PublishResult, error) {
	if opts.LockPath == "" || !opts.Lock.HeldFor(opts.LockPath) {
		return PublishResult{}, fmt.Errorf("held ticket lock required before publication")
	}
	if !opts.Verified.Valid() {
		return PublishResult{}, fmt.Errorf("verified check result required before publication")
	}
	if opts.Client == nil {
		return PublishResult{}, fmt.Errorf("remote client is required")
	}
	base, revision := opts.Verified.Base(), opts.Verified.Candidate()
	// If a pending receipt exists, always reconcile before pushing or creating.
	if raw, err := os.ReadFile(opts.PendingPath); err == nil {
		rec, err := ParsePending(raw)
		if err != nil {
			return PublishResult{}, fmt.Errorf("invalid pending receipt %s: %w", opts.PendingPath, err)
		}
		if rec.Base != base || rec.Revision != revision {
			return PublishResult{}, fmt.Errorf("pending receipt does not match verified candidate")
		}
		tip, err := opts.Client.RemoteTip(opts.Branch)
		if err != nil {
			return PublishResult{}, fmt.Errorf("cannot read remote tip for %s: %w", opts.Branch, err)
		}
		if rec.Revision == "" || tip != rec.Revision {
			if tip == "" {
				tip = "missing branch"
			}
			return PublishResult{}, fmt.Errorf("found %s on origin/%s (previous %s, expected %s)", tip, opts.Branch, rec.Previous, rec.Revision)
		}
		pages, err := opts.Client.ListDraftHistory(opts.Branch)
		if err != nil {
			return PublishResult{}, fmt.Errorf("cannot reconcile pull requests for %s: %w", opts.Branch, err)
		}
		res, err := ReconcileDraftHistory(pages, opts.Branch, rec.Revision)
		if err != nil || res.Outcome == ReconcileAmbiguous {
			return PublishResult{}, fmt.Errorf("cannot reconcile pull requests for %s: %w", opts.Branch, err)
		}
		if res.Outcome == ReconcilePublished {
			if err := os.Remove(opts.PendingPath); err != nil && !os.IsNotExist(err) {
				return PublishResult{}, err
			}
			return PublishResult{Status: StatusAlreadyPublished, PRNumber: res.PRNumber}, nil
		}
		// Revalidate scope when strict paths are active now or were active when saved.
		if opts.StrictPaths || rec.SavedStrict {
			if !IsValidSHA(rec.Base) || !opts.Client.IsAncestor(rec.Base, rec.Revision) {
				return PublishResult{}, fmt.Errorf("cannot validate ancestor base %s for %s", rec.Base, rec.Revision)
			}
			touched, err := opts.Client.CheckProtectedPaths(rec.Base, rec.Revision)
			if err != nil {
				return PublishResult{}, err
			}
			if len(touched) > 0 {
				return PublishResult{}, fmt.Errorf("Refused changes to Do not touch paths: %v", touched)
			}
		}
		prNum, err := opts.Client.CreateDraft(opts.Branch, opts.Title, rec.Body)
		if err != nil {
			return PublishResult{}, err
		}
		if err := os.Remove(opts.PendingPath); err != nil && !os.IsNotExist(err) {
			return PublishResult{}, err
		}
		return PublishResult{Status: StatusCreated, PRNumber: prNum}, nil
	} else if !os.IsNotExist(err) {
		return PublishResult{}, err
	}
	// A crash can happen after CreateDraft succeeds and after the pending
	// receipt is removed but before the caller records completion. Reconcile
	// even without a receipt before creating another draft.
	pages, err := opts.Client.ListDraftHistory(opts.Branch)
	if err != nil {
		return PublishResult{}, fmt.Errorf("cannot reconcile pull requests for %s: %w", opts.Branch, err)
	}
	reconciled, err := ReconcileDraftHistory(pages, opts.Branch, revision)
	if err != nil || reconciled.Outcome == ReconcileAmbiguous {
		return PublishResult{}, fmt.Errorf("cannot reconcile pull requests for %s: %w", opts.Branch, err)
	}
	if reconciled.Outcome == ReconcilePublished {
		return PublishResult{Status: StatusAlreadyPublished, PRNumber: reconciled.PRNumber}, nil
	}

	// Fresh publication: persist pending receipt BEFORE pushing.
	if opts.StrictPaths {
		if !IsValidSHA(base) || !opts.Client.IsAncestor(base, revision) {
			return PublishResult{}, fmt.Errorf("cannot validate ancestor base %s for %s", base, revision)
		}
		touched, err := opts.Client.CheckProtectedPaths(base, revision)
		if err != nil {
			return PublishResult{}, err
		}
		if len(touched) > 0 {
			return PublishResult{}, fmt.Errorf("Refused changes to Do not touch paths: %v", touched)
		}
	}
	rec := PendingReceipt{
		Previous:    opts.Previous,
		Revision:    revision,
		Base:        base,
		SavedStrict: opts.StrictPaths,
		Body:        opts.Body,
	}
	if err := WritePending(opts.PendingPath, os.Getpid(), rec); err != nil {
		return PublishResult{}, err
	}
	lease := opts.Previous
	if lease == "-" {
		lease = ""
	}
	if err := opts.Client.PushBranch(opts.Branch, lease, revision); err != nil {
		// Retain pending receipt because the push may have reached origin before failing.
		return PublishResult{}, err
	}
	prNum, err := opts.Client.CreateDraft(opts.Branch, opts.Title, opts.Body)
	if err != nil {
		// Retain pending receipt because creation may have succeeded before response loss.
		return PublishResult{}, err
	}
	if err := os.Remove(opts.PendingPath); err != nil && !os.IsNotExist(err) {
		return PublishResult{}, err
	}
	return PublishResult{Status: StatusCreated, PRNumber: prNum}, nil
}
