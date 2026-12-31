package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

func validConfig(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", FileName))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeConfig(t *testing.T, dir string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, FileName), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadReadsTypedCommandsAndRejectsBadValues(t *testing.T) {
	base := validConfig(t)
	root := t.TempDir()
	writeConfig(t, root, base)
	config, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(config.Check) != 3 || config.Check[0] != "go" || len(config.Try) != 3 || config.Seconds.Suite != 240 {
		t.Fatalf("unexpected typed settings: %+v", config)
	}

	cases := map[string][]byte{}
	var fields map[string]any
	if err := json.Unmarshal(base, &fields); err != nil {
		t.Fatal(err)
	}
	copyFields := func() map[string]any {
		copy := make(map[string]any, len(fields))
		for key, value := range fields {
			copy[key] = value
		}
		return copy
	}
	unknown := copyFields()
	unknown["unchecked"] = true
	cases["unknown top-level key"] = marshalConfig(t, unknown)
	badCheck := copyFields()
	badCheck["check"] = []any{}
	cases["empty command"] = marshalConfig(t, badCheck)
	badSeconds := copyFields()
	badSeconds["seconds"].(map[string]any)["stop"] = float64(1)
	cases["invalid timeout order"] = marshalConfig(t, badSeconds)
	badPath := copyFields()
	badPath["files"] = []any{"../outside"}
	cases["path traversal"] = marshalConfig(t, badPath)
	badDeny := copyFields()
	badDeny["deny"] = []any{map[string]any{"git": []string{"clean *"}, "extra": true}}
	cases["unknown nested deny key"] = marshalConfig(t, badDeny)
	cases["trailing object"] = append(append([]byte(nil), base...), []byte("{}")...)

	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			writeConfig(t, root, data)
			if _, err := Load(root); err == nil {
				t.Fatal("invalid settings were accepted")
			}
		})
	}
}

func TestLoadCommittedRejectsUntrackedAndChangedSettings(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init", "-q", "-b", "main")
	writeConfig(t, root, validConfig(t))
	if _, err := LoadCommitted(root); err == nil || !strings.Contains(err.Error(), "not tracked") {
		t.Fatalf("untracked settings result: %v", err)
	}
	git(t, root, "add", FileName)
	git(t, root, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-qm", "config")
	if _, err := LoadCommitted(root); err != nil {
		t.Fatalf("committed settings: %v", err)
	}
	writeConfig(t, root, append(validConfig(t), '\n'))
	if _, err := LoadCommitted(root); err == nil || !strings.Contains(err.Error(), "differs from the committed version") {
		t.Fatalf("changed settings result: %v", err)
	}
}

func marshalConfig(t *testing.T, value map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := proc.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
