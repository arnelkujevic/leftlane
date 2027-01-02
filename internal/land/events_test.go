//go:build unix

package land

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/arnelkujevic/leftlane/internal/proc"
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

func startTermIgnoringGH(t *testing.T, eventCount int) (<-chan EventWakeup, <-chan error, context.CancelFunc, int, int) {
	t.Helper()
	tmp := t.TempDir()
	pidFile := filepath.Join(tmp, "gh.pids")
	ghPath := filepath.Join(tmp, "gh-stuck")
	script := `#!/bin/sh
printf '%s\n' "$$" > "$PID_FILE"
trap '' TERM
(
	trap '' TERM
	while :; do sleep 0.1; done
) &
printf '%s\n' "$!" >> "$PID_FILE"
i=0
while [ "$i" -lt "$EVENT_COUNT" ]; do
	printf '%s\n' '{"event":"pull_request","action":"synchronize","head_sha":"` + headSHA1 + `"}'
	i=$((i + 1))
done
wait
`
	if err := os.WriteFile(ghPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	listener := &GHEventListener{
		GHPath: ghPath,
		Env:    append(os.Environ(), "PID_FILE="+pidFile, "EVENT_COUNT="+strconv.Itoa(eventCount)),
	}
	events, errCh := listener.Listen(ctx, "https://github.com/o/r/pull/42", []string{"pull_request"}, time.Minute)

	pgid := 0
	t.Cleanup(func() {
		cancel()
		if t.Failed() && pgid > 0 {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
	})

	startBy := time.Now().Add(time.Second)
	for {
		data, err := os.ReadFile(pidFile)
		if err == nil {
			fields := strings.Fields(string(data))
			if len(fields) >= 2 {
				var parseErr error
				pgid, parseErr = strconv.Atoi(fields[0])
				if parseErr != nil {
					t.Fatal(parseErr)
				}
				childPID, parseErr := strconv.Atoi(fields[1])
				if parseErr != nil {
					t.Fatal(parseErr)
				}
				return events, errCh, cancel, pgid, childPID
			}
		}
		if time.Now().After(startBy) {
			t.Fatalf("mock gh did not write process IDs: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForListenerCancellation(t *testing.T, errCh <-chan error) {
	t.Helper()
	select {
	case err, ok := <-errCh:
		if !ok || !errors.Is(err, context.Canceled) {
			t.Fatalf("got cancellation result %v, open=%v", err, ok)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("listener did not stop after cancellation")
	}
}

func assertProcessGroupGone(t *testing.T, pgid, childPID int) {
	t.Helper()
	until := time.Now().Add(time.Second)
	for {
		if !processGroupHasLiveProcess(pgid) {
			return
		}
		if time.Now().After(until) {
			t.Fatalf("processes survived listener cancellation: group=%v child=%v", syscall.Kill(-pgid, 0), syscall.Kill(childPID, 0))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func processGroupHasLiveProcess(pgid int) bool {
	if runtime.GOOS != "linux" {
		return syscall.Kill(-pgid, 0) == nil
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return syscall.Kill(-pgid, 0) == nil
	}
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		stat, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return syscall.Kill(-pgid, 0) == nil
			}
			continue
		}
		end := strings.LastIndexByte(string(stat), ')')
		if end < 0 {
			continue
		}
		fields := strings.Fields(string(stat[end+1:]))
		if len(fields) < 3 || fields[0] == "Z" || fields[0] == "X" {
			continue
		}
		group, err := strconv.Atoi(fields[2])
		if err == nil && group == pgid {
			return true
		}
	}
	return false
}

func TestProcessGroupHasLiveProcessDetectsRunningChild(t *testing.T) {
	cmd := proc.Command("sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	}()
	if !processGroupHasLiveProcess(cmd.Process.Pid) {
		t.Fatal("running process group was treated as gone")
	}
}

func TestGHEventListenerCancellationKillsChildWhileScannerBlocked(t *testing.T) {
	events, errCh, cancel, pgid, childPID := startTermIgnoringGH(t, 1)
	select {
	case event, ok := <-events:
		if !ok || event.Event != "pull_request" {
			t.Fatalf("got event %v, open=%v", event, ok)
		}
	case <-time.After(time.Second):
		t.Fatal("mock gh did not emit an event")
	}

	cancel()
	waitForListenerCancellation(t, errCh)
	assertProcessGroupGone(t, pgid, childPID)
}

func TestGHEventListenerCancellationKillsChildWithFullBuffer(t *testing.T) {
	events, errCh, cancel, pgid, childPID := startTermIgnoringGH(t, 9)
	bufferBy := time.Now().Add(time.Second)
	for len(events) < cap(events) {
		if time.Now().After(bufferBy) {
			t.Fatalf("event buffer filled only to %d/%d", len(events), cap(events))
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(10 * time.Millisecond)

	cancel()
	waitForListenerCancellation(t, errCh)
	assertProcessGroupGone(t, pgid, childPID)
}
