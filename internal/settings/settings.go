// Package settings loads the committed project configuration once per command.
package settings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

const FileName = "leftlane.json"

type Seconds struct {
	Suite  int `json:"suite"`
	Stop   int `json:"stop"`
	Hook   int `json:"hook"`
	Check  int `json:"check"`
	Agent  int `json:"agent"`
	Checks int `json:"checks"`
	CI     int `json:"ci"`
}

type DenyRule struct {
	Text string
	Git  []string
}

func (r *DenyRule) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("empty deny rule")
		}
		r.Text = text
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("expected a deny string or git object: %w", err)
	}
	if len(raw) != 1 || raw["git"] == nil {
		return fmt.Errorf("deny object must contain only git")
	}
	if err := json.Unmarshal(raw["git"], &r.Git); err != nil || len(r.Git) == 0 {
		return fmt.Errorf("git deny rules must be a nonempty string list")
	}
	for _, command := range r.Git {
		if strings.TrimSpace(command) == "" {
			return fmt.Errorf("empty git deny rule")
		}
	}
	return nil
}

type Config struct {
	Files       []string   `json:"files"`
	Directories []string   `json:"directories"`
	Tests       string     `json:"tests"`
	Key         string     `json:"key"`
	Deny        []DenyRule `json:"deny"`
	Seconds     Seconds    `json:"seconds"`
	Check       []string   `json:"check"`
	Try         []string   `json:"try"`
}

func Load(dir string) (Config, error) {
	config, _, err := load(dir)
	return config, err
}

func load(dir string) (Config, []byte, error) {
	name := filepath.Join(dir, FileName)
	info, err := os.Lstat(name)
	if err != nil {
		return Config{}, nil, fmt.Errorf("read %s: %w", FileName, err)
	}
	if !info.Mode().IsRegular() {
		return Config{}, nil, fmt.Errorf("%s must be a regular file", FileName)
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return Config{}, nil, fmt.Errorf("read %s: %w", FileName, err)
	}
	var config Config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&config); err != nil {
		return Config{}, nil, fmt.Errorf("decode %s: %w", FileName, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Config{}, nil, fmt.Errorf("decode %s: expected one JSON object", FileName)
	}
	if err := config.Validate(); err != nil {
		return Config{}, nil, fmt.Errorf("%s: %w", FileName, err)
	}
	return config, data, nil
}

func LoadCommitted(dir string) (Config, error) {
	root, err := proc.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return Config{}, fmt.Errorf("leftlane.json requires a Git project: %w", err)
	}
	dir = strings.TrimSpace(string(root))
	config, current, err := load(dir)
	if err != nil {
		return Config{}, err
	}
	tracked := proc.Command("git", "-C", dir, "ls-files", "--error-unmatch", "--", FileName)
	if out, err := tracked.CombinedOutput(); err != nil {
		return Config{}, fmt.Errorf("%s is not tracked: %s", FileName, strings.TrimSpace(string(out)))
	}
	committed := proc.Command("git", "-C", dir, "show", "HEAD:"+FileName)
	data, err := committed.Output()
	if err != nil {
		return Config{}, fmt.Errorf("%s is not in HEAD: %w", FileName, err)
	}
	if !bytes.Equal(current, data) {
		return Config{}, fmt.Errorf("%s differs from the committed version", FileName)
	}
	return config, nil
}

func (c Config) Validate() error {
	if len(c.Files) == 0 || len(c.Directories) == 0 || len(c.Deny) == 0 {
		return fmt.Errorf("files, directories and deny must be nonempty")
	}
	if err := protectedPaths(c.Files, c.Directories); err != nil {
		return err
	}
	if err := patterns(c.Tests, c.Key); err != nil {
		return err
	}
	if err := c.Seconds.validate(); err != nil {
		return err
	}
	if err := command("check", c.Check); err != nil {
		return err
	}
	return command("try", c.Try)
}

func protectedPaths(files, directories []string) error {
	seen := make(map[string]bool, len(files)+len(directories))
	for _, name := range append(slices.Clone(files), directories...) {
		if name == "" || path.IsAbs(name) || path.Clean(name) != name || name == "." || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("invalid protected path %q", name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate protected path %q", name)
		}
		seen[name] = true
	}
	return nil
}

func patterns(tests, key string) error {
	if strings.TrimSpace(tests) == "" || strings.ContainsAny(tests, "'\r\n\x00") ||
		strings.TrimSpace(key) == "" || strings.ContainsAny(key, "'\r\n\x00") || strings.Contains(key, "/") {
		return fmt.Errorf("tests and key must be single shell patterns")
	}
	return nil
}

func (s Seconds) validate() error {
	if s.Suite <= 0 || s.Stop <= s.Suite || s.Hook <= s.Stop ||
		s.Hook > math.MaxInt/1000 || s.Check <= 0 || s.Agent <= 0 || s.Checks <= 0 ||
		s.CI <= 0 || s.CI%60 != 0 {
		return fmt.Errorf("invalid seconds: use positive values, suite < stop < hook and whole minutes for ci")
	}
	return nil
}

func command(name string, args []string) error {
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		return fmt.Errorf("%s command must be a nonempty argument list", name)
	}
	for _, arg := range args {
		if strings.ContainsRune(arg, '\x00') {
			return fmt.Errorf("%s command contains a NUL argument", name)
		}
	}
	return nil
}
