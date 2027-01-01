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
	"github.com/arnelkujevic/leftlane/internal/testutil"
)

func TestBootstrapChecksPinnedReleaseAndCache(t *testing.T) {
	for _, shell := range bootstrapShells(t) {
		t.Run(shell.name, func(t *testing.T) {
			f := newBootstrapFixture(t)
			out, err := f.run(shell.args, "")
			if err != nil || strings.TrimSpace(string(out)) != f.version {
				t.Fatalf("bootstrap install: %v, output=%q", err, out)
			}
			if data, err := os.ReadFile(f.curlLog); err != nil || strings.Count(string(data), "called\n") != 1 {
				t.Fatalf("curl calls=%d, want one", strings.Count(string(data), "called\n"))
			}

			cached := filepath.Join(f.home, ".cache", "leftlane", f.digest, "leftlane")
			if err := os.WriteFile(cached, []byte("changed cache"), 0o755); err != nil {
				t.Fatal(err)
			}
			out, err = f.run(shell.args, "")
			if err == nil || !strings.Contains(string(out), "cached binary checksum mismatch") {
				t.Fatalf("changed cache accepted: err=%v output=%q", err, out)
			}
			if data, err := os.ReadFile(f.curlLog); err != nil || strings.Count(string(data), "called\n") != 1 {
				t.Fatalf("tampered cache triggered a download: curl calls=%d", strings.Count(string(data), "called\n"))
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
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	shells := []bootstrapShell{{name: "sh", args: []string{sh}}}
	if path, err := exec.LookPath("dash"); err == nil {
		shells = append(shells, bootstrapShell{name: "dash", args: []string{path}})
	}
	if path, err := exec.LookPath("busybox"); err == nil {
		shells = append(shells, bootstrapShell{name: "busybox", args: []string{path, "sh"}})
	}
	return shells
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
	assetPath, err := testutil.WriteExecutable(root, "release-asset", string(asset))
	if err != nil {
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
	if _, err := testutil.WriteExecutable(bin, "curl", curl); err != nil {
		t.Fatal(err)
	}
	if _, err := testutil.WriteExecutable(bin, "uname", un); err != nil {
		t.Fatal(err)
	}
	bootstrap, err := os.ReadFile(filepath.Join("..", "..", "leftlane"))
	if err != nil {
		t.Fatalf("read bootstrap: %v", err)
	}
	if _, err := testutil.WriteExecutable(root, "leftlane", string(bootstrap)); err != nil {
		t.Fatal(err)
	}
	pin := fmt.Sprintf("version=%s\n", version)
	for _, target := range releaseTargets {
		pin += fmt.Sprintf("%s-%s=%s\n", target.OS, target.Arch, digestText)
	}
	write(t, filepath.Join(root, "leftlane.pin"), []byte(pin))
	return &bootstrapFixture{root: root, home: home, assetPath: assetPath, curlLog: curlLog, version: version, digest: digestText}
}

func (f *bootstrapFixture) run(shell []string, mode string) ([]byte, error) {
	args := append(append([]string(nil), shell[1:]...), filepath.Join(f.root, "leftlane"), "version")
	cmd := proc.Command(shell[0], args...)
	cmd.Env = []string{
		"HOME=" + f.home,
		"CURL_LOG=" + f.curlLog,
		"CURL_MODE=" + mode,
		"RELEASE_FILE=" + f.assetPath,
		"PATH=" + filepath.Join(f.root, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
	}
	return cmd.CombinedOutput()
}
