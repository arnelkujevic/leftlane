//go:build unix

package publication

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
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
	select {}
}

func TestTicketLockExcludesAnotherOwnerAndCloses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ticket.lock")
	first, err := AcquireTicketLock(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := AcquireTicketLock(path); !errors.Is(err, ErrLocked) {
		if second != nil {
			_ = second.Close()
		}
		t.Fatalf("second owner = %v, %v; want ErrLocked", second, err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := AcquireTicketLock(path)
	if err != nil {
		t.Fatalf("lock remained held after close: %v", err)
	}
	_ = second.Close()
}

func TestTicketLockIsReleasedAfterSIGKILL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ticket.lock")
	ready := filepath.Join(dir, "ready")
	cmd := exec.Command(os.Args[0], "-test.run=^TestTicketLockHelperProcess$")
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
	if contender, err := AcquireTicketLock(path); !errors.Is(err, ErrLocked) {
		if contender != nil {
			_ = contender.Close()
		}
		t.Fatalf("live child did not exclude contender: %v", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("SIGKILL child unexpectedly succeeded")
	}
	lock, err := AcquireTicketLock(path)
	if err != nil {
		t.Fatalf("kernel did not release flock after SIGKILL: %v", err)
	}
	defer func() { _ = lock.Close() }()
	data, err := os.ReadFile(path)
	if err != nil || len(data) != 0 {
		t.Fatalf("lock file contains PID data: %q, %v", data, err)
	}
}

func TestTicketLockRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ticket.lock")
	if err := os.Symlink(filepath.Join(dir, "target"), path); err != nil {
		t.Fatal(err)
	}
	if lock, err := AcquireTicketLock(path); err == nil || errors.Is(err, ErrLocked) {
		if lock != nil {
			_ = lock.Close()
		}
		t.Fatalf("symlink lock should fail closed, got %v", err)
	}
}
