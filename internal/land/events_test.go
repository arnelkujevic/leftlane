//go:build unix

package land

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeListener struct {
	events    []EventWakeup
	errAfter  error
	cancelled atomic.Bool
	done      chan struct{}
}

func (f *fakeListener) Listen(ctx context.Context, prURL string, events []string, timeout time.Duration) (<-chan EventWakeup, <-chan error) {
	ch := make(chan EventWakeup, len(f.events)+2)
	errCh := make(chan error, 1)
	if f.done == nil {
		f.done = make(chan struct{})
	}
	go func() {
		defer close(f.done)
		defer close(ch)
		defer close(errCh)
		for _, ev := range f.events {
			select {
			case ch <- ev:
			case <-ctx.Done():
				f.cancelled.Store(true)
				errCh <- ctx.Err()
				return
			}
		}
		if f.errAfter != nil {
			errCh <- f.errAfter
			return
		}
		<-ctx.Done()
		f.cancelled.Store(true)
		errCh <- ctx.Err()
	}()
	return ch, errCh
}

func TestEventListenerWakeupDedupStaleAndFewerCalls(t *testing.T) {
	// Simulated 10-minute PR with 30s polling (20 polls) vs event wakeup (2 calls: initial + final wakeup!).
	pendingPR := PRState{
		Number:            42,
		URL:               "https://github.com/o/r/pull/42",
		State:             "OPEN",
		IsDraft:           boolPtr(false),
		IsCrossRepository: boolPtr(false),
		ReviewDecision:    "REVIEW_REQUIRED",
		BaseRefName:       "main",
		HeadRefName:       "feat/ok",
		HeadRefOid:        headSHA1,
		StatusCheckRollup: []CheckEntry{{Name: "check", Status: "IN_PROGRESS"}},
	}
	readyPR := approvedGreenPR(headSHA1)

	// Event path: includes stale check_suite for another SHA and duplicate consecutive review events.
	var evFetches atomic.Int32
	fl := &fakeListener{
		done: make(chan struct{}),
		events: []EventWakeup{
			{Event: "check_suite", Action: "completed", SHA: headSHA2}, // stale SHA -> skipped
			{Event: "pull_request_review", Action: "submitted", SHA: headSHA1},
			{Event: "pull_request_review", Action: "submitted", SHA: headSHA1}, // duplicate -> skipped
		},
	}
	evRes, err := WaitForPR(context.Background(), WaitOptions{
		PRNumber:        42,
		PRURL:           "https://github.com/o/r/pull/42",
		BaseBranch:      "main",
		ExpectedHead:    headSHA1,
		RequireApproval: true,
		Deadline:        10 * time.Minute,
		PollInterval:    30 * time.Second,
		Listener:        fl,
		FetchPR: func(ctx context.Context, pr int) (PRState, error) {
			if evFetches.Add(1) == 1 {
				return pendingPR, nil
			}
			return readyPR, nil
		},
	})
	if err != nil || !evRes.UsedEvents || evRes.Fallbacks != 0 || evRes.Wakeups != 1 {
		t.Fatalf("event path unexpected: res=%+v err=%v", evRes, err)
	}
	<-fl.done
	if !fl.cancelled.Load() {
		t.Fatal("event listener was not cancelled on exit")
	}

	// Polling path over the same simulated 10-minute wait (becomes ready on poll #20).
	var pollFetches atomic.Int32
	var simNow time.Time
	pollRes, err := WaitForPR(context.Background(), WaitOptions{
		PRNumber:        42,
		BaseBranch:      "main",
		ExpectedHead:    headSHA1,
		RequireApproval: true,
		Deadline:        10 * time.Minute,
		PollInterval:    30 * time.Second,
		Now:             func() time.Time { return simNow },
		Sleep: func(ctx context.Context, d time.Duration) error {
			simNow = simNow.Add(d)
			return nil
		},
		FetchPR: func(ctx context.Context, pr int) (PRState, error) {
			if pollFetches.Add(1) < 20 {
				return pendingPR, nil
			}
			return readyPR, nil
		},
	})
	if err != nil || pollRes.UsedEvents {
		t.Fatalf("polling path unexpected: res=%+v err=%v", pollRes, err)
	}
	if evRes.APICalls >= pollRes.APICalls {
		t.Fatalf("expected fewer API calls on event path (%d) than polling (%d)", evRes.APICalls, pollRes.APICalls)
	}
	t.Logf("10m PR gh calls: events=%d (wakeups=%d) vs polling=%d", evRes.APICalls, evRes.Wakeups, pollRes.APICalls)
}

func TestFallbackOldCLIDeniedExit8MalformedAndNewSHA(t *testing.T) {
	tmp := t.TempDir()
	// Mock gh that mimics old CLI (unknown command), denied access, exit 8, and malformed JSON.
	writeMock := func(name, body string) string {
		p := filepath.Join(tmp, name)
		_ = os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755)
		return p
	}
	oldGH := writeMock("gh-old", `echo 'unknown command "event" for "gh"' >&2; exit 1`)
	exit8GH := writeMock("gh-exit8", `exit 8`)
	deniedGH := writeMock("gh-denied", `echo 'HTTP 403 forbidden' >&2; exit 1`)
	malformedGH := writeMock("gh-badjson", `echo '{not-json'; echo '{"event":"pull_request_review","action":"submitted","head_sha":"`+headSHA1+`"}'`)

	pendingPR := PRState{
		Number:            7,
		State:             "OPEN",
		IsDraft:           boolPtr(false),
		IsCrossRepository: boolPtr(false),
		ReviewDecision:    "REVIEW_REQUIRED",
		BaseRefName:       "main",
		HeadRefName:       "feat/x",
		HeadRefOid:        headSHA1,
		StatusCheckRollup: []CheckEntry{{Name: "check", Status: "IN_PROGRESS"}},
	}
	readyPR := approvedGreenPR(headSHA1)

	for _, tc := range []struct {
		name         string
		ghPath       string
		wantFallback int
	}{
		{"old_cli", oldGH, 1},
		{"exit_8", exit8GH, 1},
		{"denied", deniedGH, 1},
		{"malformed_then_valid", malformedGH, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n atomic.Int32
			l := &GHEventListener{GHPath: tc.ghPath}
			res, err := WaitForPR(context.Background(), WaitOptions{
				PRNumber:        7,
				PRURL:           "https://github.com/o/r/pull/7",
				BaseBranch:      "main",
				ExpectedHead:    headSHA1,
				RequireApproval: true,
				Deadline:        5 * time.Second,
				PollInterval:    10 * time.Millisecond,
				Listener:        l,
				FetchPR: func(ctx context.Context, pr int) (PRState, error) {
					if n.Add(1) == 1 {
						return pendingPR, nil
					}
					return readyPR, nil
				},
			})
			if err != nil || res.Fallbacks != tc.wantFallback {
				t.Fatalf("%s: got fallbacks=%d want=%d err=%v", tc.name, res.Fallbacks, tc.wantFallback, err)
			}
		})
	}

	// Duplicate subscription rejected.
	l := &GHEventListener{GHPath: writeMock("gh-sleep", "sleep 5")}
	ctx1, cancel1 := context.WithCancel(context.Background())
	_, _ = l.Listen(ctx1, "https://github.com/o/r/pull/99", nil, 5*time.Second)
	_, errCh2 := l.Listen(context.Background(), "https://github.com/o/r/pull/99", nil, 5*time.Second)
	if err := <-errCh2; err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate subscription error, got %v", err)
	}
	cancel1()

	// Newer SHA aborts wait immediately.
	var calls atomic.Int32
	newer := approvedGreenPR(headSHA2)
	_, err := WaitForPR(context.Background(), WaitOptions{
		PRNumber:        7,
		PRURL:           "https://github.com/o/r/pull/7",
		BaseBranch:      "main",
		ExpectedHead:    headSHA1,
		RequireApproval: true,
		Deadline:        5 * time.Second,
		PollInterval:    10 * time.Millisecond,
		Listener:        &fakeListener{events: []EventWakeup{{Event: "pull_request", Action: "synchronize", SHA: headSHA2}}},
		FetchPR: func(ctx context.Context, pr int) (PRState, error) {
			if calls.Add(1) == 1 {
				return pendingPR, nil
			}
			return newer, nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "head changed") {
		t.Fatalf("expected head changed error, got %v", err)
	}
}

func TestDeadlineAndCancellation(t *testing.T) {
	pendingPR := PRState{
		Number:            8,
		State:             "OPEN",
		IsDraft:           boolPtr(false),
		IsCrossRepository: boolPtr(false),
		ReviewDecision:    "REVIEW_REQUIRED",
		BaseRefName:       "main",
		HeadRefName:       "feat/slow",
		HeadRefOid:        headSHA1,
		StatusCheckRollup: []CheckEntry{{Name: "check", Status: "IN_PROGRESS"}},
	}
	fl := &fakeListener{}
	_, err := WaitForPR(context.Background(), WaitOptions{
		PRNumber:        8,
		PRURL:           "https://github.com/o/r/pull/8",
		BaseBranch:      "main",
		ExpectedHead:    headSHA1,
		RequireApproval: true,
		Deadline:        80 * time.Millisecond,
		PollInterval:    20 * time.Millisecond,
		Listener:        fl,
		FetchPR: func(ctx context.Context, pr int) (PRState, error) {
			return pendingPR, nil
		},
	})
	if err != context.DeadlineExceeded {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if !fl.cancelled.Load() {
		t.Fatal("listener was not stopped on deadline expiration")
	}
}
