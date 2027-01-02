//go:build unix

package publication

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

const lockHelperPathEnv = "LEFTLANE_TEST_TICKET_LOCK_PATH"
const lockHelperReadyEnv = "LEFTLANE_TEST_TICKET_LOCK_READY"

func TestTicketLockHelperProcess(t *testing.T) {
	path := os.Getenv(lockHelperPathEnv)
	if path == "" {
		return
	}
	lock, err := AcquireTicketLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	if err := os.WriteFile(os.Getenv(lockHelperReadyEnv), []byte("ready"), 0o600); err != nil {
		t.Fatal(err)
	}
	for {
		time.Sleep(time.Hour)
	}
}

func TestTicketLockIsReleasedAfterSIGKILL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ticket.lock")
	ready := filepath.Join(dir, "ready")
	cmd := proc.Command(os.Args[0], "-test.run=^TestTicketLockHelperProcess$")
	cmd.Env = append(os.Environ(), lockHelperPathEnv+"="+path, lockHelperReadyEnv+"="+ready)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("child did not acquire the flock")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := AcquireTicketLock(path); !errors.Is(err, ErrLocked) {
		t.Fatalf("live child did not exclude contender: %v", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	lock, err := AcquireTicketLock(path)
	if err != nil {
		t.Fatalf("kernel did not release flock after SIGKILL: %v", err)
	}
	defer func() { _ = lock.Close() }()
}
