package policy

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func load(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../..", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestInvalidSource(t *testing.T) {
	data := load(t, source)
	t.Chdir(t.TempDir())
	if err := os.Mkdir("scripts", 0700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"files", "directories", "deny", "git", "malformed"} {
		t.Run(key, func(t *testing.T) {
			var p map[string]any
			if err := json.Unmarshal(data, &p); err != nil {
				t.Fatal(err)
			}
			switch key {
			case "git":
				p["deny"] = []any{map[string]any{}}
			default:
				delete(p, key)
			}
			bad, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			if key == "malformed" {
				bad = append(bad, '{')
			}
			if err := os.WriteFile(source, bad, 0600); err != nil {
				t.Fatal(err)
			}
			for _, write := range []bool{false, true} {
				err := Render(write, io.Discard)
				if err == nil || !strings.Contains(err.Error(), source) || !strings.Contains(err.Error(), "sh scripts/render-policy.sh --write") {
					t.Fatalf("write=%v: %v", write, err)
				}
			}
		})
	}
}

func TestKeyBoundary(t *testing.T) {
	p, err := parse(load(t, source))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := regexp.Compile(p.Key); err == nil {
		t.Fatal("expected Perl lookahead unsupported by Go")
	}
	header := "-----BEGIN RSA " + "PRIVATE KEY-----"
	token := strings.Repeat("x", 16)
	for _, file := range []string{"scripts/check.sh", ".githooks/pre-push"} {
		pattern := regexp.MustCompile(`if \(/([^/\n]+)/\) \{`).FindSubmatch(load(t, file))
		if len(pattern) != 2 || string(pattern[1]) != p.Key {
			t.Fatalf("%s: changed Perl pattern", file)
		}
		for sample, want := range map[string]bool{
			header: true, header + "\n": true, header + "\x00": false, header + "\x00" + header: true,
			strings.TrimSuffix(header, "-"): false, "gho_" + token: true, "ghu_" + token[:15]: false, "ghz_" + token: false,
		} {
			cmd := exec.Command("perl", "-0777", "-ne", `print /$ENV{PATTERN}/ ? 1 : 0`)
			cmd.Env = []string{"PATTERN=" + string(pattern[1])}
			cmd.Stdin = strings.NewReader(sample)
			got, err := cmd.Output()
			if err != nil || len(got) != 1 || (got[0] == '1') != want {
				t.Errorf("%s %q: got %s, %v, want %v", file, sample, got, err, want)
			}
		}
	}
}
