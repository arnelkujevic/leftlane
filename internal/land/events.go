//go:build unix

package land

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

// EventWakeup describes one wakeup returned by an event listener.
// Events never authorize a merge directly — callers always re-query PR state.
type EventWakeup struct {
	Event  string `json:"event"`
	Action string `json:"action"`
	SHA    string `json:"head_sha"`
}

// WaitMode records whether waiting used events or bounded polling fallback.
type WaitMode string

const (
	WaitModeEvents  WaitMode = "events"
	WaitModePolling WaitMode = "polling"
)

// ErrEventsUnsupported signals the host gh CLI lacks `event listen`, access is
// denied, or it exited with code 8 (auth/unsupported) so polling must take over.
var ErrEventsUnsupported = errors.New("gh event listen unsupported or denied")

// EventListener streams wakeup signals for one PR URL until ctx is cancelled,
// timeout elapses, or the stream closes. Implementations must stop underlying
// subprocesses on every exit and avoid duplicate subscriptions.
type EventListener interface {
	Listen(ctx context.Context, prURL string, events []string, timeout time.Duration) (<-chan EventWakeup, <-chan error)
}

// GHEventListener invokes `gh event listen --resource <url> --event ... --timeout <secs>`
// in its own process group and terminates the group cleanly on every exit.
type GHEventListener struct {
	GHPath string
	Env    []string

	mu     sync.Mutex
	active map[string]bool
}

// Listen starts at most one active subscription per prURL.
func (g *GHEventListener) Listen(ctx context.Context, prURL string, events []string, timeout time.Duration) (<-chan EventWakeup, <-chan error) {
	ch := make(chan EventWakeup, 8)
	errCh := make(chan error, 1)

	if strings.TrimSpace(prURL) == "" {
		errCh <- fmt.Errorf("pr URL is required")
		close(ch)
		close(errCh)
		return ch, errCh
	}
	g.mu.Lock()
	if g.active == nil {
		g.active = make(map[string]bool)
	}
	if g.active[prURL] {
		g.mu.Unlock()
		errCh <- fmt.Errorf("duplicate subscription for %s", prURL)
		close(ch)
		close(errCh)
		return ch, errCh
	}
	g.active[prURL] = true
	g.mu.Unlock()

	if len(events) == 0 {
		events = []string{
			"check_suite",
			"pull_request_review",
			"pull_request",
		}
	}
	timeoutSecs := int(timeout.Seconds())
	if timeoutSecs < 1 {
		timeoutSecs = 1
	}
	ghBin := g.GHPath
	if ghBin == "" {
		ghBin = "gh"
	}
	args := []string{"event", "listen", "--resource", prURL}
	for _, ev := range events {
		args = append(args, "--event", ev)
	}
	args = append(args, "--timeout", strconv.Itoa(timeoutSecs))

	go func() {
		defer func() {
			g.mu.Lock()
			delete(g.active, prURL)
			g.mu.Unlock()
			close(ch)
			close(errCh)
		}()

		cmd := proc.Command(ghBin, args...)
		if g.Env != nil {
			cmd.Env = g.Env
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			errCh <- err
			return
		}
		var stderrBuf strings.Builder
		cmd.Stderr = &stderrBuf
		if err := cmd.Start(); err != nil {
			errCh <- fmt.Errorf("%w: %v", ErrEventsUnsupported, err)
			return
		}
		pgid := cmd.Process.Pid
		stopCh := make(chan struct{})
		watchDone := make(chan struct{})
		go func() {
			defer close(watchDone)
			select {
			case <-ctx.Done():
			case <-stopCh:
				if ctx.Err() == nil {
					return
				}
			}
			_ = syscall.Kill(-pgid, syscall.SIGTERM)
			timer := time.NewTimer(250 * time.Millisecond)
			defer timer.Stop()
			<-timer.C
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}()

		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var wu EventWakeup
			// Malformed JSON wakes nothing; ignore safely without failing the listener.
			if json.Unmarshal([]byte(line), &wu) != nil {
				continue
			}
			select {
			case ch <- wu:
			case <-ctx.Done():
				_ = cmd.Wait()
				<-watchDone
				errCh <- ctx.Err()
				return
			}
		}
		close(stopCh)
		waitErr := cmd.Wait()
		<-watchDone
		if ctx.Err() != nil {
			errCh <- ctx.Err()
			return
		}
		if waitErr != nil {
			var ee *exec.ExitError
			if errors.As(waitErr, &ee) && ee.ExitCode() == 8 {
				errCh <- fmt.Errorf("%w: exit 8", ErrEventsUnsupported)
				return
			}
			errText := strings.ToLower(stderrBuf.String())
			if strings.Contains(errText, "unknown command") || strings.Contains(errText, "forbidden") || strings.Contains(errText, "403") || strings.Contains(errText, "not accessible") {
				errCh <- fmt.Errorf("%w: %s", ErrEventsUnsupported, strings.TrimSpace(stderrBuf.String()))
				return
			}
			errCh <- waitErr
		}
	}()

	return ch, errCh
}

// WaitOptions configures WaitForPR.
type WaitOptions struct {
	PRNumber        int
	PRURL           string
	BaseBranch      string
	ExpectedHead    string
	RequiredCheck   string
	RequireApproval bool
	Deadline        time.Duration
	PollInterval    time.Duration
	Events          []string
	Listener        EventListener // nil forces polling fallback
	FetchPR         func(ctx context.Context, prNumber int) (PRState, error)
	Sleep           func(ctx context.Context, d time.Duration) error // injectable for deterministic tests
	Now             func() time.Time
}

// WaitResult records the final authoritative PR state, mode used, and call counts.
type WaitResult struct {
	PR          PRState
	Mode        WaitMode
	APICalls    int
	Wakeups     int
	Fallbacks   int
	UsedEvents  bool
	Elapsed     time.Duration
	TerminalErr error
}

// WaitForPR waits until the PR passes ValidatePreMerge, hits a terminal
// failure (closed, draft, fork, red check, head changed), context is cancelled,
// or Deadline expires. Events only wake the loop — authoritative PR state is
// always re-queried after every wakeup. Falls back cleanly to bounded polling
// if events are unsupported, denied, or exit unexpectedly.
func WaitForPR(ctx context.Context, opts WaitOptions) (WaitResult, error) {
	if opts.FetchPR == nil {
		return WaitResult{}, fmt.Errorf("FetchPR callback is required")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	sleepFn := opts.Sleep
	if sleepFn == nil {
		sleepFn = func(c context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-c.Done():
				return c.Err()
			case <-t.C:
				return nil
			}
		}
	}
	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = 15 * time.Second
	}
	deadlineDur := opts.Deadline
	if deadlineDur <= 0 {
		deadlineDur = 30 * time.Minute
	}

	start := now()
	waitCtx, cancel := context.WithTimeout(ctx, deadlineDur)
	defer cancel()

	res := WaitResult{Mode: WaitModePolling}
	checkNow := func() (PRState, bool, error) {
		pr, err := opts.FetchPR(waitCtx, opts.PRNumber)
		res.APICalls++
		if err != nil {
			return PRState{}, false, err
		}
		if opts.ExpectedHead != "" && pr.HeadRefOid != opts.ExpectedHead {
			return pr, true, fmt.Errorf("head changed from %s to %s", opts.ExpectedHead, pr.HeadRefOid)
		}
		if pr.State != "OPEN" {
			return pr, true, fmt.Errorf("is %s", pr.State)
		}
		if pr.IsDraft == nil || *pr.IsDraft {
			return pr, true, fmt.Errorf("is a draft")
		}
		if pr.IsCrossRepository == nil || *pr.IsCrossRepository {
			return pr, true, fmt.Errorf("comes from a fork")
		}
		if opts.BaseBranch != "" && pr.BaseRefName != opts.BaseBranch {
			return pr, true, fmt.Errorf("goes into %s, not %s", pr.BaseRefName, opts.BaseBranch)
		}
		if pr.ReviewDecision == "CHANGES_REQUESTED" {
			return pr, true, fmt.Errorf("a reviewer asked for changes")
		}
		if eval := EvaluateRequiredCheck(pr.StatusCheckRollup, opts.RequiredCheck); eval == CheckRed {
			return pr, true, fmt.Errorf("required check %q is red", requiredCheckOrDefault(opts.RequiredCheck))
		}
		if err := ValidatePreMerge(pr, opts.BaseBranch, opts.ExpectedHead, opts.RequiredCheck, opts.RequireApproval); err == nil {
			return pr, true, nil
		}
		return pr, false, nil
	}

	// Initial authoritative query before subscribing or polling.
	pr, done, err := checkNow()
	res.PR = pr
	if err != nil && done {
		res.Elapsed = now().Sub(start)
		res.TerminalErr = err
		return res, err
	}
	if done {
		res.Elapsed = now().Sub(start)
		return res, nil
	}

	// Try optional event listener first if provided.
	if opts.Listener != nil && opts.PRURL != "" {
		subCtx, subCancel := context.WithCancel(waitCtx)
		evCh, errCh := opts.Listener.Listen(subCtx, opts.PRURL, opts.Events, deadlineDur)
		res.Mode = WaitModeEvents
		res.UsedEvents = true
		var lastEventKey string
		fallback := false
	eventLoop:
		for {
			select {
			case <-waitCtx.Done():
				subCancel()
				res.Elapsed = now().Sub(start)
				return res, waitCtx.Err()
			case ev, ok := <-evCh:
				if !ok {
					// Stream ended cleanly without meeting deadline; check once then fall back.
					fallback = true
					break eventLoop
				}
				// Deduplicate identical consecutive events to prevent busy loops.
				key := ev.Event + "|" + ev.Action + "|" + ev.SHA
				if ev.Event != "" && key == lastEventKey {
					continue
				}
				lastEventKey = key
				// Ignore stale check_suite events for another head.
				if ev.SHA != "" && opts.ExpectedHead != "" && ev.SHA != opts.ExpectedHead && ev.Event == "check_suite" {
					continue
				}
				res.Wakeups++
				pr, done, err = checkNow()
				res.PR = pr
				if err != nil && done {
					subCancel()
					res.Elapsed = now().Sub(start)
					res.TerminalErr = err
					return res, err
				}
				if done {
					subCancel()
					res.Elapsed = now().Sub(start)
					return res, nil
				}
			case lerr := <-errCh:
				if lerr != nil {
					if waitCtx.Err() != nil {
						subCancel()
						res.Elapsed = now().Sub(start)
						return res, waitCtx.Err()
					}
					fallback = true
					break eventLoop
				}
			}
		}
		subCancel()
		if fallback {
			res.Fallbacks++
			res.Mode = WaitModePolling
		}
	}

	// Bounded polling fallback (also runs when events are unsupported/denied).
	for {
		if err := sleepFn(waitCtx, pollInterval); err != nil {
			res.Elapsed = now().Sub(start)
			return res, err
		}
		pr, done, err = checkNow()
		res.PR = pr
		if err != nil && done {
			res.Elapsed = now().Sub(start)
			res.TerminalErr = err
			return res, err
		}
		if done {
			res.Elapsed = now().Sub(start)
			return res, nil
		}
	}
}
