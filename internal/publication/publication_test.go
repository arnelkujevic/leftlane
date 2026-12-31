//go:build unix

package publication

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/judge"
)

const (
	shaBase = "1111111111111111111111111111111111111111"
	shaRev1 = "2222222222222222222222222222222222222222"
	shaRev2 = "3333333333333333333333333333333333333333"
)

type fakeRemote struct {
	mu          sync.Mutex
	tip         string
	pages       []byte
	ancestors   bool
	touched     []string
	tipErr      error
	listErr     error
	pushErr     error
	createErr   error
	createdNum  int
	pushCalls   int
	createCalls int
	listCalls   int
	tipCalls    int
	acceptOnErr bool // simulates lost response after server accepted create/push
}

func (f *fakeRemote) RemoteTip(branch string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tipCalls++
	if f.tipErr != nil {
		return "", f.tipErr
	}
	return f.tip, nil
}

func (f *fakeRemote) ListDraftHistory(branch string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	if f.pages == nil {
		return []byte("[]"), nil
	}
	return f.pages, nil
}

func (f *fakeRemote) IsAncestor(base, revision string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ancestors
}

func (f *fakeRemote) CheckProtectedPaths(base, revision string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.touched, nil
}

func (f *fakeRemote) PushBranch(branch, leasePrevious, revision string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushCalls++
	if f.pushErr != nil {
		if f.acceptOnErr {
			f.tip = revision
		}
		return f.pushErr
	}
	f.tip = revision
	return nil
}

func (f *fakeRemote) RunCheck(context.Context, string) (int, error) { return 0, nil }

func makeVerified(t *testing.T, client *fakeRemote, revision string) judge.Verified {
	t.Helper()
	verified, err := judge.Check(context.Background(), judge.Options{
		Base: shaBase, Candidate: revision, Checks: []string{"scripts/check.sh"},
	}, client)
	if err != nil {
		t.Fatal(err)
	}
	return verified
}

func publishWithLock(t *testing.T, opts PublishOptions) (PublishResult, error) {
	t.Helper()
	lock, err := AcquireTicketLock(opts.LockPath)
	if err != nil {
		return PublishResult{}, err
	}
	defer func() { _ = lock.Close() }()
	opts.Lock = lock
	return Publish(opts)
}

func (f *fakeRemote) CreateDraft(branch, title, body string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createCalls++
	if f.createErr != nil {
		if f.acceptOnErr {
			f.pages = []byte(fmt.Sprintf(`[{"number":%d,"state":"open","head":{"ref":%q,"sha":%q,"repo":{"id":1}},"base":{"repo":{"id":1}}}]`, f.createdNum, branch, f.tip))
		}
		return 0, f.createErr
	}
	f.pages = []byte(fmt.Sprintf(`[{"number":%d,"state":"open","head":{"ref":%q,"sha":%q,"repo":{"id":1}},"base":{"repo":{"id":1}}}]`, f.createdNum, branch, f.tip))
	return f.createdNum, nil
}

func TestCrashRecoveryMatrix(t *testing.T) {
	newPaths := func() (lock, pending string) {
		dir := t.TempDir()
		return filepath.Join(dir, "lock"), filepath.Join(dir, "pending")
	}
	pid := os.Getpid()

	// 1. Interruption before push: pending exists, remote missing -> fails closed, retains receipt.
	t.Run("interrupt_before_push", func(t *testing.T) {
		lock, pending := newPaths()
		if err := WritePending(pending, pid, PendingReceipt{Previous: "-", Revision: shaRev1, Base: shaBase, SavedStrict: false, Body: "draft body\n"}); err != nil {
			t.Fatal(err)
		}
		fr := &fakeRemote{tip: "", ancestors: true}
		if _, err := publishWithLock(t, PublishOptions{LockPath: lock, PendingPath: pending, Branch: "ticket/1", Title: "T", Body: "draft body\n", Previous: "-", Verified: makeVerified(t, fr, shaRev1), Client: fr}); err == nil {
			t.Fatal("expected failure when remote branch missing with pending receipt")
		}
		if fr.pushCalls != 0 || fr.createCalls != 0 {
			t.Fatalf("unexpected remote writes: push=%d create=%d", fr.pushCalls, fr.createCalls)
		}
		if _, err := os.Stat(pending); err != nil {
			t.Fatal("pending receipt was not retained")
		}
	})

	// 2. Interruption after push (no PR yet) -> reconciles none, 0 extra pushes, 1 draft created, receipt cleared.
	t.Run("interrupt_after_push", func(t *testing.T) {
		lock, pending := newPaths()
		if err := WritePending(pending, pid, PendingReceipt{Previous: "-", Revision: shaRev1, Base: shaBase, SavedStrict: false, Body: "draft body\n"}); err != nil {
			t.Fatal(err)
		}
		fr := &fakeRemote{tip: shaRev1, pages: []byte("[]"), ancestors: true, createdNum: 42}
		res, err := publishWithLock(t, PublishOptions{LockPath: lock, PendingPath: pending, Branch: "ticket/1", Title: "T", Body: "draft body\n", Previous: "-", Verified: makeVerified(t, fr, shaRev1), Client: fr})
		if err != nil || res.Status != StatusCreated || res.PRNumber != 42 {
			t.Fatalf("got %+v err=%v", res, err)
		}
		if fr.pushCalls != 0 || fr.createCalls != 1 || fr.listCalls != 1 {
			t.Fatalf("retry counts mismatch: push=%d create=%d list=%d", fr.pushCalls, fr.createCalls, fr.listCalls)
		}
		if _, err := os.Stat(pending); !os.IsNotExist(err) {
			t.Fatal("pending receipt should be cleared after confirmed create")
		}
		t.Logf("after_push recovery: push=%d create=%d reconcile=%d", fr.pushCalls, fr.createCalls, fr.listCalls)
	})

	// 3. Interruption after accepted creation with lost response (on page 2!) -> reconciles already_published, 0 extra pushes/creates.
	t.Run("lost_create_response_multipage", func(t *testing.T) {
		lock, pending := newPaths()
		fr := &fakeRemote{ancestors: true, createdNum: 99, createErr: errors.New("connection reset"), acceptOnErr: true}
		_, err := publishWithLock(t, PublishOptions{LockPath: lock, PendingPath: pending, Branch: "ticket/9", Title: "T", Body: "body\n", Previous: "-", Verified: makeVerified(t, fr, shaRev1), Client: fr})
		if err == nil {
			t.Fatal("expected lost-response error on first attempt")
		}
		if _, statErr := os.Stat(pending); statErr != nil {
			t.Fatal("pending receipt must be retained after lost create response")
		}
		// Place accepted PR on page 2 alongside a closed older PR on page 1.
		fr.createErr = nil
		fr.pages = []byte(fmt.Sprintf(
			`[{"number":10,"state":"closed","head":{"ref":"ticket/9","sha":%q,"repo":{"id":1}},"base":{"repo":{"id":1}}}]`+"\n"+
				`[{"number":99,"state":"open","head":{"ref":"ticket/9","sha":%q,"repo":{"id":1}},"base":{"repo":{"id":1}}}]`,
			shaRev2, shaRev1,
		))
		res, err := publishWithLock(t, PublishOptions{LockPath: lock, PendingPath: pending, Branch: "ticket/9", Title: "T", Body: "body\n", Previous: "-", Verified: makeVerified(t, fr, shaRev1), Client: fr})
		if err != nil || res.Status != StatusAlreadyPublished || res.PRNumber != 99 {
			t.Fatalf("reconcile failed: %+v err=%v", res, err)
		}
		if fr.pushCalls != 1 || fr.createCalls != 1 {
			t.Fatalf("expected exactly 1 push and 1 create across crash+restart, got push=%d create=%d", fr.pushCalls, fr.createCalls)
		}
		if _, statErr := os.Stat(pending); !os.IsNotExist(statErr) {
			t.Fatal("pending receipt should be cleared after reconciliation")
		}
		t.Logf("lost_create recovery: total push=%d create=%d reconcile=%d", fr.pushCalls, fr.createCalls, fr.listCalls)
	})

	// 4. Closed draft with matching SHA counts as already published (before cleanup crash).
	t.Run("closed_draft_matching_sha", func(t *testing.T) {
		lock, pending := newPaths()
		if err := WritePending(pending, pid, PendingReceipt{Previous: "-", Revision: shaRev1, Base: shaBase, Body: "b\n"}); err != nil {
			t.Fatal(err)
		}
		fr := &fakeRemote{
			tip:       shaRev1,
			ancestors: true,
			pages:     []byte(fmt.Sprintf(`[{"number":55,"state":"closed","head":{"ref":"ticket/5","sha":%q,"repo":{"id":1}},"base":{"repo":{"id":1}}}]`, shaRev1)),
		}
		res, err := publishWithLock(t, PublishOptions{LockPath: lock, PendingPath: pending, Branch: "ticket/5", Title: "T", Body: "b\n", Previous: "-", Verified: makeVerified(t, fr, shaRev1), Client: fr})
		if err != nil || res.Status != StatusAlreadyPublished || res.PRNumber != 55 {
			t.Fatalf("closed draft got %+v err=%v", res, err)
		}
		if fr.pushCalls != 0 || fr.createCalls != 0 {
			t.Fatalf("unexpected writes: push=%d create=%d", fr.pushCalls, fr.createCalls)
		}
	})

	// 5. Tightened exclusions on retry refuse publication and retain pending receipt.
	t.Run("tightened_exclusions_refused", func(t *testing.T) {
		lock, pending := newPaths()
		// Legacy 3-field v0.3.0 receipt (saved without strict=1)
		if err := os.WriteFile(pending, []byte(fmt.Sprintf("- %s %s\nlegacy body\n", shaRev1, shaBase)), 0o600); err != nil {
			t.Fatal(err)
		}
		fr := &fakeRemote{tip: shaRev1, pages: []byte("[]"), ancestors: true, touched: []string{"scripts/land.sh"}}
		if _, err := publishWithLock(t, PublishOptions{LockPath: lock, PendingPath: pending, Branch: "ticket/6", Title: "T", Body: "b\n", Previous: "-", Verified: makeVerified(t, fr, shaRev1), StrictPaths: true, Client: fr}); err == nil || !strings.Contains(err.Error(), "Do not touch") {
			t.Fatalf("expected strict path refusal on retry, got %v", err)
		}
		if fr.createCalls != 0 {
			t.Fatalf("must not create draft on violated strict scope: create=%d", fr.createCalls)
		}
		if _, err := os.Stat(pending); err != nil {
			t.Fatal("pending receipt must remain after scope refusal")
		}
	})

	// 6. Ambiguous remote state (open PR different SHA, partial page, fork repo ID) fails closed.
	t.Run("ambiguous_states_fail_closed", func(t *testing.T) {
		for name, pages := range map[string]string{
			"open_other_sha": fmt.Sprintf(`[{"number":7,"state":"open","head":{"ref":"ticket/7","sha":%q,"repo":{"id":1}},"base":{"repo":{"id":1}}}]`, shaRev2),
			"partial_page":   `[{"number":7,"state":"open"`,
			"foreign_fork":   fmt.Sprintf(`[{"number":7,"state":"closed","head":{"ref":"ticket/7","sha":%q,"repo":{"id":99}},"base":{"repo":{"id":1}}}]`, shaRev1),
			"empty_response": "",
		} {
			res, err := ReconcileDraftHistory([]byte(pages), "ticket/7", shaRev1)
			if err == nil || res.Outcome != ReconcileAmbiguous {
				t.Fatalf("%s: expected ambiguous error, got %+v err=%v", name, res, err)
			}
		}
	})
}

func TestPublishDoesNotDuplicateAfterReceiptCleanup(t *testing.T) {
	dir := t.TempDir()
	fr := &fakeRemote{
		tip: shaRev1, ancestors: true, createdNum: 42,
		pages: []byte(fmt.Sprintf(`[{"number":42,"state":"open","head":{"ref":"ticket/1","sha":%q,"repo":{"id":1}},"base":{"repo":{"id":1}}}]`, shaRev1)),
	}
	result, err := publishWithLock(t, PublishOptions{LockPath: filepath.Join(dir, "lock"), PendingPath: filepath.Join(dir, "pending"), Branch: "ticket/1", Title: "T", Body: "body\n", Previous: "-", Verified: makeVerified(t, fr, shaRev1), Client: fr})
	if err != nil || result.Status != StatusAlreadyPublished || result.PRNumber != 42 || fr.pushCalls != 0 || fr.createCalls != 0 {
		t.Fatalf("result=%+v err=%v push=%d create=%d", result, err, fr.pushCalls, fr.createCalls)
	}
}

func TestPublishRejectsUnverifiedCandidate(t *testing.T) {
	dir := t.TempDir()
	remote := &fakeRemote{ancestors: true, createdNum: 17}
	_, err := publishWithLock(t, PublishOptions{
		LockPath:    filepath.Join(dir, "lock"),
		PendingPath: filepath.Join(dir, "pending"),
		Branch:      "ticket/1",
		Title:       "Ticket",
		Body:        "draft body\n",
		Previous:    "-",
		Client:      remote,
	})
	if err == nil || remote.pushCalls != 0 || remote.createCalls != 0 {
		t.Fatalf("unverified candidate published: err=%v push=%d create=%d", err, remote.pushCalls, remote.createCalls)
	}
}
