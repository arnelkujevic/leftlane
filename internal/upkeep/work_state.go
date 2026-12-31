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
	WorkCommitting WorkPhase = "committing"
	WorkReviewing  WorkPhase = "reviewing"
	WorkChecking   WorkPhase = "checking"
	WorkPublishing WorkPhase = "publishing"
	WorkWaiting    WorkPhase = "waiting"
)

// WorkState is stored beside a retained writer working copy.
type WorkState struct {
	Job              string    `json:"job,omitempty"`
	Ticket           int       `json:"ticket"`
	Base             string    `json:"base"`
	Phase            WorkPhase `json:"phase"`
	BudgetUsedMillis int64     `json:"budget_used_ms"`
	Outcome          string    `json:"outcome,omitempty"`
}

const maxWorkStateBytes = 16 * 1024

// WorkStatePathFor keeps ticket and cleanup recovery records independent.
func WorkStatePathFor(worktree string, job string, ticket int) string {
	key := job
	if ticket > 0 {
		key = fmt.Sprintf("ticket-%d", ticket)
	}
	return filepath.Clean(worktree) + "." + key + ".leftlane-state"
}

// SaveWorkStateAt atomically replaces a keyed sidecar beside worktree.
func SaveWorkStateAt(worktree, path string, state WorkState) error {
	if err := validateWorkState(worktree, state); err != nil {
		return err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".leftlane-state-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	defer func() { _ = temp.Close() }()
	if err := temp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := temp.Write(data); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		return err
	}
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

// LoadWorkStateAt reads and validates a keyed sidecar beside worktree.
func LoadWorkStateAt(worktree, path string) (WorkState, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return WorkState{}, err
	}
	if !info.Mode().IsRegular() {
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
	info, err := os.Lstat(worktree)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("worktree %s is not a directory", worktree)
	}
	if state.Ticket < 0 || state.Ticket == 0 && state.Job != "cleanup" || !publication.IsValidSHA(state.Base) || strings.TrimSpace(state.Base) != state.Base || state.BudgetUsedMillis < 0 {
		return fmt.Errorf("invalid work state for ticket %d", state.Ticket)
	}
	switch state.Phase {
	case WorkWriting, WorkCommitting, WorkReviewing, WorkChecking, WorkPublishing, WorkWaiting:
		return nil
	default:
		return fmt.Errorf("invalid work phase %q", state.Phase)
	}
}
