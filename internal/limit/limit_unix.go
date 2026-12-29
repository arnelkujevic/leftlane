//go:build unix

package limit

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

// Run executes args[0] with args[1:] in its own process group, bounded by
// requestedSeconds (or an earlier inherited LIMIT_DEADLINE). It returns the
// child exit code (including 125), 127 when the program cannot start, 124 on
// timeout, 130 on SIGINT, or 143 on SIGTERM/SIGHUP.
func Run(requestedSeconds int, args []string, opts Options) int {
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	if requestedSeconds <= 0 || len(args) == 0 {
		fmt.Fprintln(stderr, "usage: leftlane limit <seconds> <command> [argument ...]")
		return 2
	}
	env := opts.Env
	if env == nil {
		env = os.Environ()
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	grace := opts.GracePeriod
	if grace <= 0 {
		grace = DefaultGracePeriod
	}

	effective, deadline, expired := resolveDeadline(requestedSeconds, env, nowFn().Unix())
	if expired {
		fmt.Fprintf(stderr, "stopped after 0 seconds (inherited deadline expired): %s\n", strings.Join(args, " "))
		return 124
	}

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = opts.Dir
	cmd.Stdin = opts.Stdin
	cmd.Stdout = opts.Stdout
	cmd.Stderr = stderr
	cmd.Env = withDeadlineEnv(env, deadline)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", args[0], err)
		return 127
	}

	pgid := cmd.Process.Pid
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigCh)

	timer := time.NewTimer(time.Duration(effective) * time.Second)
	defer timer.Stop()

	select {
	case err := <-done:
		return waitStatusCode(err)
	case <-timer.C:
		stopGroup(pgid, done, grace)
		fmt.Fprintf(stderr, "stopped after %d seconds: %s\n", effective, strings.Join(args, " "))
		return 124
	case sig := <-sigCh:
		stopGroup(pgid, done, grace)
		if sig == syscall.SIGINT {
			return 130
		}
		return 143
	}
}

func stopGroup(pgid int, done <-chan error, grace time.Duration) {
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	deadline := time.Now().Add(grace)
	exited := false
	for {
		if !exited {
			select {
			case <-done:
				exited = true
			default:
			}
		}
		if err := syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) {
			break
		}
		if !time.Now().Before(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	if !exited {
		<-done
	}
}

func waitStatusCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				return 128 + int(ws.Signal())
			}
			return ws.ExitStatus()
		}
		return exitErr.ExitCode()
	}
	return 1
}
