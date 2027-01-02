//go:build unix

package publication

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// ErrLocked indicates another run holds the ticket lock.
var ErrLocked = errors.New("locked by another run")

// TicketLock holds a kernel flock for the owner's lifetime on a stable empty file.
type TicketLock struct {
	path string
	file *os.File
}

// AcquireTicketLock takes an exclusive nonblocking flock, released by the kernel on process exit.
func AcquireTicketLock(path string) (*TicketLock, error) {
	if path == "" {
		return nil, fmt.Errorf("ticket lock path is required")
	}
	path = filepath.Clean(path)
	fd, err := syscall.Open(path, syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, inspectMsg(path)
		}
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	if file == nil {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("open ticket lock %s", path)
	}
	fail := func(err error) (*TicketLock, error) { _ = file.Close(); return nil, err }
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return fail(inspectMsg(path))
	}
	if err := file.Chmod(0o600); err != nil {
		return fail(err)
	}
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return fail(ErrLocked)
		}
		return fail(err)
	}
	return &TicketLock{path: path, file: file}, nil
}

// HeldFor reports whether this handle still owns path.
func (l *TicketLock) HeldFor(path string) bool {
	return l != nil && l.file != nil && l.path == filepath.Clean(path)
}

// Close releases the flock and descriptor while preserving the inode for contenders.
func (l *TicketLock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	file := l.file
	l.file = nil
	return errors.Join(syscall.Flock(int(file.Fd()), syscall.LOCK_UN), file.Close())
}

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

// AcquireLock is the legacy child-process bridge used by upkeep.sh. It remains
// until the shell ticket entry point is replaced by the in-process Go route.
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

// ReleaseLock is the legacy child-process bridge used by upkeep.sh.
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
