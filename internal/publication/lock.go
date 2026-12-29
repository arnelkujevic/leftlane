//go:build unix

// Package publication preserves single-publication invariants across crashes,
// restarts, and concurrent workers using flocked PID locks, atomic pending
// receipts, strict scope revalidation, and full-history PR reconciliation.
package publication

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// ErrLocked indicates another live worker holds the ticket lock (exit 3).
var ErrLocked = errors.New("locked by another run")

var pidRe = regexp.MustCompile(`^([1-9][0-9]{0,9})\n?$`)

func inspectMsg(path string) error {
	return fmt.Errorf("inspect %s and remove it only after confirming no worker owns it", path)
}

func validatePIDFile(path string) (int, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, false, nil
		}
		return 0, false, inspectMsg(path)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return 0, false, inspectMsg(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false, inspectMsg(path)
	}
	m := pidRe.FindStringSubmatch(string(data))
	if m == nil {
		return 0, false, inspectMsg(path)
	}
	pid, err := strconv.Atoi(m[1])
	if err != nil || pid <= 0 || pid > 2147483647 {
		return 0, false, inspectMsg(path)
	}
	return pid, true, nil
}

// AcquireLock serializes PID inspection and replacement using guardPath.
// Returns ErrLocked if a live process holds path. Stale ESRCH locks are
// atomically replaced. Symlinks, non-regular files, and corrupt PIDs fail closed.
func AcquireLock(path, guardPath string, selfPID int) error {
	if selfPID <= 0 || selfPID > 2147483647 {
		return fmt.Errorf("invalid self pid %d", selfPID)
	}
	guard, err := os.OpenFile(guardPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer guard.Close()
	if err := syscall.Flock(int(guard.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(guard.Fd()), syscall.LOCK_UN)

	pid, exists, err := validatePIDFile(path)
	if err != nil {
		return err
	}
	if exists {
		err := syscall.Kill(pid, 0)
		if err == nil || errors.Is(err, syscall.EPERM) {
			if errors.Is(err, syscall.EPERM) {
				return inspectMsg(path)
			}
			return ErrLocked
		}
		if !errors.Is(err, syscall.ESRCH) {
			return inspectMsg(path)
		}
	}

	tmpPath := fmt.Sprintf("%s.%d", path, selfPID)
	if err := os.WriteFile(tmpPath, []byte(fmt.Sprintf("%d\n", selfPID)), 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// ReleaseLock removes path only if it currently contains selfPID.
func ReleaseLock(path, guardPath string, selfPID int) error {
	guard, err := os.OpenFile(guardPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer guard.Close()
	if err := syscall.Flock(int(guard.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(guard.Fd()), syscall.LOCK_UN)

	pid, exists, err := validatePIDFile(path)
	if err != nil {
		return err
	}
	if exists && pid == selfPID {
		return os.Remove(path)
	}
	return nil
}

// IsValidSHA reports whether s is a lowercase 40- or 64-character hex commit ID.
func IsValidSHA(s string) bool {
	return shaRe.MatchString(strings.TrimSpace(s))
}
