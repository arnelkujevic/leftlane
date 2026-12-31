package upkeep

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkStateRoundTripKeepsWorkingCopy(t *testing.T) {
	work := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	edit := filepath.Join(work, "draft.go")
	if err := os.WriteFile(edit, []byte("unfinished edit"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := WorkState{Ticket: 42, Base: strings.Repeat("a", 40), Phase: WorkWriting, BudgetUsedMillis: 1234}
	if err := SaveWorkState(work, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadWorkState(work)
	if err != nil || got != want {
		t.Fatalf("LoadWorkState = %+v, %v; want %+v", got, err, want)
	}
	if data, err := os.ReadFile(edit); err != nil || string(data) != "unfinished edit" {
		t.Fatalf("working copy edit = %q, %v", data, err)
	}
	statePath := WorkStatePath(work)
	if filepath.Dir(statePath) != filepath.Dir(work) || statePath == filepath.Join(work, ".leftlane-state") {
		t.Fatalf("state file is not a sibling of the working copy: %s", statePath)
	}
	info, err := os.Stat(statePath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state file mode = %v, %v", info, err)
	}
}

func TestWorkStateRejectsInvalidStateAndCorruptFile(t *testing.T) {
	work := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, state := range []WorkState{
		{},
		{Ticket: 0, Base: strings.Repeat("a", 40), Phase: WorkWriting},
		{Ticket: 42, Base: "bad", Phase: WorkWriting},
		{Ticket: 42, Base: strings.Repeat("a", 40), Phase: "unknown"},
		{Ticket: 42, Base: strings.Repeat("a", 40), Phase: WorkWriting, BudgetUsedMillis: -1},
	} {
		if err := SaveWorkState(work, state); err == nil {
			t.Fatalf("SaveWorkState accepted %+v", state)
		}
	}
	if err := os.WriteFile(WorkStatePath(work), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWorkState(work); err == nil {
		t.Fatal("LoadWorkState accepted corrupt state")
	}
}
