package dist

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

func TestBootstrapChecksPinnedReleaseAndCache(t *testing.T) {
	for _, shell := range bootstrapShells(t) {
		t.Run(shell.name, func(t *testing.T) {
			f := newBootstrapFixture(t)
			out, err := f.run(shell.args, "")
			if err != nil || strings.TrimSpace(string(out)) != f.version {
				t.Fatalf("bootstrap install: %v, output=%q", err, out)
			}
			if got := lineCount(t, f.curlLog); got != 1 {
				t.Fatalf("curl calls=%d, want one", got)
			}

			cached := filepath.Join(f.home, ".cache", "leftlane", f.digest, "leftlane")
			if err := os.WriteFile(cached, []byte("changed cache"), 0o755); err != nil {
				t.Fatal(err)
			}
			out, err = f.run(shell.args, "")
			if err == nil || !strings.Contains(string(out), "cached binary checksum mismatch") {
				t.Fatalf("changed cache accepted: err=%v output=%q", err, out)
			}
			if got := lineCount(t, f.curlLog); got != 1 {
				t.Fatalf("tampered cache triggered a download: curl calls=%d", got)
			}
		})
	}
}

func TestBootstrapRejectsChangedReleaseAsset(t *testing.T) {
	for _, shell := range bootstrapShells(t) {
		t.Run(shell.name, func(t *testing.T) {
			f := newBootstrapFixture(t)
			if err := os.WriteFile(f.assetPath, []byte("changed release"), 0o755); err != nil {
				t.Fatal(err)
			}
			out, err := f.run(shell.args, "")
			if err == nil || !strings.Contains(string(out), "downloaded binary checksum mismatch") {
				t.Fatalf("changed release asset accepted: err=%v output=%q", err, out)
			}
			if _, err := os.Stat(filepath.Join(f.home, ".cache", "leftlane", f.digest, "leftlane")); !os.IsNotExist(err) {
				t.Fatalf("changed release asset left an executable cache entry: %v", err)
			}
		})
	}
}

func TestBootstrapRemovesHalfFinishedDownload(t *testing.T) {
	for _, shell := range bootstrapShells(t) {
		t.Run(shell.name, func(t *testing.T) {
			f := newBootstrapFixture(t)
			out, err := f.run(shell.args, "partial")
			if err == nil || !strings.Contains(string(out), "download failed") {
				t.Fatalf("partial download passed: err=%v output=%q", err, out)
			}
			cache := filepath.Join(f.home, ".cache", "leftlane", f.digest)
			entries, err := os.ReadDir(cache)
			if err != nil || len(entries) != 0 {
				t.Fatalf("partial download remained in cache: entries=%v err=%v", entries, err)
			}

			out, err = f.run(shell.args, "")
			if err != nil || strings.TrimSpace(string(out)) != f.version {
				t.Fatalf("bootstrap did not recover after partial download: err=%v output=%q", err, out)
			}
		})
	}
}

type bootstrapShell struct {
	name string
	args []string
}

type bootstrapFixture struct {
	root, home, assetPath, curlLog, version, digest string
}

func bootstrapShells(t *testing.T) []bootstrapShell {
	t.Helper()
	shells := []bootstrapShell{{name: "sh", args: []string{mustLookPath(t, "sh")}}}
	if path, err := exec.LookPath("dash"); err == nil {
		shells = append(shells, bootstrapShell{name: "dash", args: []string{path}})
	}
	if path, err := exec.LookPath("busybox"); err == nil {
		shells = append(shells, bootstrapShell{name: "busybox", args: []string{path, "sh"}})
	}
	return shells
}

func mustLookPath(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func newBootstrapFixture(t *testing.T) *bootstrapFixture {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	version := readVersion(t, filepath.Join("..", ".."))
	asset := []byte("#!/bin/sh\nprintf '%s\\n' '" + version + "'\n")
	digest := sha256.Sum256(asset)
	digestText := hex.EncodeToString(digest[:])
	assetPath := filepath.Join(root, "release-asset")
	if err := os.WriteFile(assetPath, asset, 0o755); err != nil {
		t.Fatal(err)
	}
	curlLog := filepath.Join(root, "curl.log")
	curl := `#!/bin/sh
out=
while [ "$#" -gt 0 ]; do
  if [ "$1" = -o ]; then out=$2; shift 2; else shift; fi
done
printf 'called\n' >>"$CURL_LOG"
if [ "$CURL_MODE" = partial ]; then printf partial >"$out"; exit 22; fi
cp "$RELEASE_FILE" "$out"
`
	un := `#!/bin/sh
case "$1" in -s) echo Linux ;; -m) echo x86_64 ;; *) exit 2 ;; esac
`
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(curl), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "uname"), []byte(un), 0o755); err != nil {
		t.Fatal(err)
	}
	bootstrap, err := os.ReadFile(filepath.Join("..", "..", "leftlane"))
	if err != nil {
		t.Fatalf("read bootstrap: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "leftlane"), bootstrap, 0o755); err != nil {
		t.Fatal(err)
	}
	pin := fmt.Sprintf("version=%s\n", version)
	for _, target := range releaseTargets {
		pin += fmt.Sprintf("%s-%s=%s\n", target.OS, target.Arch, digestText)
	}
	if err := os.WriteFile(filepath.Join(root, "leftlane.pin"), []byte(pin), 0o644); err != nil {
		t.Fatal(err)
	}
	return &bootstrapFixture{root: root, home: home, assetPath: assetPath, curlLog: curlLog, version: version, digest: digestText}
}

func (f *bootstrapFixture) run(shell []string, mode string) ([]byte, error) {
	args := append(append([]string(nil), shell[1:]...), filepath.Join(f.root, "leftlane"), "version")
	cmd := proc.Command(shell[0], args...)
	cmd.Env = bootstrapEnv(os.Environ(), map[string]string{
		"HOME":         f.home,
		"CURL_LOG":     f.curlLog,
		"CURL_MODE":    mode,
		"RELEASE_FILE": f.assetPath,
		"PATH":         filepath.Join(f.root, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
	})
	return cmd.CombinedOutput()
}

func bootstrapEnv(base []string, values map[string]string) []string {
	result := append([]string(nil), base...)
	for key, value := range values {
		prefix := key + "="
		found := false
		for i, item := range result {
			if strings.HasPrefix(item, prefix) {
				result[i] = prefix + value
				found = true
				break
			}
		}
		if !found {
			result = append(result, prefix+value)
		}
	}
	return result
}

func lineCount(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return len(strings.Fields(string(data)))
}
