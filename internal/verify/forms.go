package verify

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Only carry a clone-local pin when it matches the package selected by the operator.
func (s *session) copyHookPin(base string) error {
	resolver := getEnv(s.env, "LEFTLANE_RESOLVER")
	if resolver == "" {
		return nil
	}
	path, rc := s.runOut(s.project, "git", "rev-parse", "--path-format=absolute", "--git-path", "agent-cli")
	if rc != 0 {
		return fmt.Errorf("cannot locate agent-cli")
	}
	path = strings.TrimSpace(path)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16384 {
		return fmt.Errorf("invalid agent-cli")
	}
	version, err := os.ReadFile(filepath.Join(s.kit, "VERSION"))
	if err != nil {
		return err
	}
	want := strings.Join([]string{resolver, getEnv(s.env, "LEFTLANE_STORE"), strings.TrimSpace(string(version)), getEnv(s.env, "LEFTLANE_PIN"), ""}, "\n")
	pin, err := os.ReadFile(path)
	if err != nil || string(pin) != want {
		return fmt.Errorf("agent-cli does not match the selected package")
	}
	return os.WriteFile(filepath.Join(base, ".git", "agent-cli"), pin, 0600)
}

// Parse the kit's plain block form. Leave other YAML syntax to the compatibility reader.
func formAnswers(data []byte) (string, bool, error) {
	var out strings.Builder
	seen := map[string]bool{}
	fields := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n  - type: ")
	header := strings.Split(fields[0], "\n")
	if len(header) != 3 || !strings.HasPrefix(header[0], "name: ") || !strings.HasPrefix(header[1], "description: ") || header[2] != "body:" {
		return "", false, nil
	}
	plain := func(value string) bool {
		return value != "" && value != "0" && strings.TrimSpace(value) == value && !strings.ContainsAny(value[:1], "#>|&*!%@{}[]`'\"") && !strings.Contains(value, " #") && !strings.Contains(value, ": ")
	}
	if !plain(header[0][6:]) || !plain(header[1][13:]) {
		return "", false, nil
	}
	for i, block := range fields[1:] {
		lines := strings.Split(strings.TrimSuffix(block, "\n"), "\n")
		if len(lines) < 4 || lines[0] != "textarea" || !strings.HasPrefix(lines[1], "    id: ") || lines[2] != "    attributes:" || !strings.HasPrefix(lines[3], "      label: ") {
			return "", false, nil
		}
		id := strings.TrimPrefix(lines[1], "    id: ")
		label := strings.TrimPrefix(lines[3], "      label: ")
		if !plain(id) || !plain(label) {
			return "", false, nil
		}
		rest := lines[4:]
		if len(rest) > 0 && strings.HasPrefix(rest[0], "      description: ") && plain(strings.TrimPrefix(rest[0], "      description: ")) {
			rest = rest[1:]
		}
		if len(rest) > 0 && !(len(rest) == 2 && rest[0] == "    validations:" && rest[1] == "      required: true") {
			return "", false, nil
		}
		if seen[label] || seen["id "+id] {
			return "", true, fmt.Errorf("%s: twice", label)
		}
		seen[label], seen["id "+id] = true, true
		fmt.Fprintf(&out, "### %s\n\nverify answer %d\n\n", label, i+1)
	}
	if out.Len() == 0 {
		return "", true, fmt.Errorf("no field")
	}
	return out.String(), true, nil
}
