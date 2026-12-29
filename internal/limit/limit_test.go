//go:build unix

package limit

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestParseSeconds(t *testing.T) {
	for _, good := range []string{"1", "30", "3600"} {
		if n, err := ParseSeconds(good); err != nil || n <= 0 {
			t.Fatalf("ParseSeconds(%q) = %d, %v", good, n, err)
		}
	}
	for _, bad := range []string{"", "0", "01", "-1", "1.5", "abc", "999999999999999999999"} {
		if _, err := ParseSeconds(bad); err == nil {
			t.Fatalf("ParseSeconds(%q) expected error", bad)
		}
	}
}

func TestExitCodesAndEnvPropagation(t *testing.T) {
	// Normal exit code including 125 must NOT become 124
	for _, want := range []int{0, 7, 125} {
		var out, errBuf bytes.Buffer
		got := Run(5, []string{"sh", "-c", "exit " + strconv.Itoa(want)}, Options{Stdout: &out, Stderr: &errBuf})
		if got != want {
			t.Fatalf("exit %d: got %d (stderr=%q)", want, got, errBuf.String())
		}
	}

	// Missing binary -> 127
	var errBuf bytes.Buffer
	if got := Run(5, []string{"leftlane-no-such-program-93"}, Options{Stderr: &errBuf}); got != 127 {
		t.Fatalf("missing binary: got %d, want 127", got)
	}

	// Environment propagation + LIMIT_DEADLINE
	before := time.Now().Unix()
	var out bytes.Buffer
	env := append(os.Environ(), "PROBE_VALUE=hello-93")
	if got := Run(30, []string{"sh", "-c", `printf '%s|%s' "$PROBE_VALUE" "$LIMIT_DEADLINE"`}, Options{Stdout: &out, Stderr: &errBuf, Env: env}); got != 0 {
		t.Fatalf("env probe exit %d (stderr=%q)", got, errBuf.String())
	}
	parts := strings.SplitN(out.String(), "|", 2)
	if len(parts) != 2 || parts[0] != "hello-93" {
		t.Fatalf("env probe output %q", out.String())
	}
	dl, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || dl < before+25 {
		t.Fatalf("unexpected LIMIT_DEADLINE %q (before=%d)", parts[1], before)
	}
}

func TestInheritedDeadlineNeverExtendsAndExpiredStopsWithoutLaunch(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "should-not-exist")
	now := time.Now().Unix()

	// Already expired inherited deadline returns 124 without launching child
	var errBuf bytes.Buffer
	env := append(os.Environ(), "LIMIT_DEADLINE="+strconv.FormatInt(now-1, 10))
	if got := Run(30, []string{"sh", "-c", "echo ran >" + marker}, Options{Stderr: &errBuf, Env: env}); got != 124 {
		t.Fatalf("expired deadline: got %d, want 124", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("expired deadline still launched child (marker exists)")
	}
	if !strings.Contains(errBuf.String(), "inherited deadline expired") {
		t.Fatalf("missing expired message: %q", errBuf.String())
	}

	// Earlier inherited deadline clamps requested timeout
	var out bytes.Buffer
	early := now + 5
	env = append(os.Environ(), "LIMIT_DEADLINE="+strconv.FormatInt(early, 10))
	if got := Run(60, []string{"sh", "-c", `printf '%s' "$LIMIT_DEADLINE"`}, Options{Stdout: &out, Stderr: &errBuf, Env: env}); got != 0 {
		t.Fatalf("clamped deadline exit %d", got)
	}
	if out.String() != strconv.FormatInt(early, 10) {
		t.Fatalf("LIMIT_DEADLINE = %q, want clamped %d", out.String(), early)
	}
}

func TestTimeoutKillsTermIgnoringGrandchildNoLateMarker(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pids")
	lateMarker := filepath.Join(dir, "late")
	script := `trap "" TERM; echo $$ >"$PIDFILE"; (trap "" TERM; sleep 2; echo late >"$LATE") & echo $! >>"$PIDFILE"; wait`
	env := append(os.Environ(), "PIDFILE="+pidFile, "LATE="+lateMarker)

	var errBuf bytes.Buffer
	t0 := time.Now()
	got := Run(1, []string{"sh", "-c", script}, Options{
		Stderr:      &errBuf,
		Env:         env,
		GracePeriod: 300 * time.Millisecond,
	})
	elapsed := time.Since(t0)
	if got != 124 {
		t.Fatalf("timeout exit = %d, want 124 (stderr=%q)", got, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "stopped after 1 seconds:") {
		t.Fatalf("missing timeout message: %q", errBuf.String())
	}
	if elapsed > 3*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}

	// Wait past the grandchild's sleep to prove no late marker is written
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(lateMarker); !os.IsNotExist(err) {
		t.Fatalf("surviving grandchild wrote late marker")
	}

	pidBytes, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read pidfile: %v", err)
	}
	for _, line := range strings.Fields(string(pidBytes)) {
		pid, err := strconv.Atoi(line)
		if err != nil {
			continue
		}
		if err := syscall.Kill(pid, 0); err == nil {
			// Check zombie vs live; on Linux wait already reaps direct child, grandchild reparents
			statBytes, _ := os.ReadFile("/proc/" + line + "/stat")
			if !strings.Contains(string(statBytes), ") Z ") {
				t.Fatalf("process %d still alive after timeout", pid)
			}
		}
	}
}
