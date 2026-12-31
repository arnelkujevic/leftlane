package upkeep

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/publication"
)

// WorkPhase is the last durable step reached by a ticket run.
type WorkPhase string

const (
	WorkWriting    WorkPhase = "writing"
	WorkReviewing  WorkPhase = "reviewing"
	WorkChecking   WorkPhase = "checking"
	WorkPublishing WorkPhase = "publishing"
	WorkWaiting    WorkPhase = "waiting"
)

// WorkState is stored beside a retained writer working copy.
type WorkState struct {
	Ticket           int       `json:"ticket"`
	Base             string    `json:"base"`
	Phase            WorkPhase `json:"phase"`
	BudgetUsedMillis int64     `json:"budget_used_ms"`
}

const maxWorkStateBytes = 16 * 1024

// WorkStatePath returns the sidecar path adjacent to the retained worktree.
func WorkStatePath(worktree string) string { return filepath.Clean(worktree) + ".leftlane-state" }

// SaveWorkState atomically replaces the small state sidecar without touching
// any file in the writer's working copy.
func SaveWorkState(worktree string, state WorkState) error {
	if err := validateWorkState(worktree, state); err != nil {
		return err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := WorkStatePath(worktree)
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".leftlane-state-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil && (!info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) {
		return fmt.Errorf("inspect work state %s", path)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		return err
	}
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := directory.Sync()
	closeErr := directory.Close()
	return errors.Join(syncErr, closeErr)
}

// LoadWorkState reads and validates the sidecar next to a retained worktree.
func LoadWorkState(worktree string) (WorkState, error) {
	path := WorkStatePath(worktree)
	info, err := os.Lstat(path)
	if err != nil {
		return WorkState{}, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > maxWorkStateBytes {
		return WorkState{}, fmt.Errorf("invalid work state file %s", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return WorkState{}, err
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return WorkState{}, fmt.Errorf("work state changed while opening %s", path)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxWorkStateBytes+1))
	if err != nil || len(data) > maxWorkStateBytes {
		return WorkState{}, fmt.Errorf("read work state %s", path)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state WorkState
	if err := decoder.Decode(&state); err != nil {
		return WorkState{}, fmt.Errorf("parse work state %s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return WorkState{}, fmt.Errorf("parse work state %s: trailing data", path)
	}
	if err := validateWorkState(worktree, state); err != nil {
		return WorkState{}, err
	}
	return state, nil
}

func validateWorkState(worktree string, state WorkState) error {
	if strings.TrimSpace(worktree) == "" {
		return fmt.Errorf("worktree path is required")
	}
	info, err := os.Lstat(worktree)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("worktree %s is not a directory", worktree)
	}
	if state.Ticket <= 0 || !publication.IsValidSHA(state.Base) || strings.TrimSpace(state.Base) != state.Base || state.BudgetUsedMillis < 0 {
		return fmt.Errorf("invalid work state for ticket %d", state.Ticket)
	}
	switch state.Phase {
	case WorkWriting, WorkReviewing, WorkChecking, WorkPublishing, WorkWaiting:
		return nil
	default:
		return fmt.Errorf("invalid work phase %q", state.Phase)
	}
}
