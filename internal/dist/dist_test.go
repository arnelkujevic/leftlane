package dist

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0700); err != nil {
		t.Fatal(err)
	}
}

func TestPinnedInstall(t *testing.T) {
	parent, store := t.TempDir(), t.TempDir()
	const version = "1.2.3"
	dir, err := Stage(parent, version)
	if err != nil {
		t.Fatal(err)
	}
	pin := filepath.Join(parent, "trusted")
	data, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, pin, data)
	path, err := Install(dir, store, version, pin)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Install(dir, store, version, pin); err != nil || again != path {
		t.Fatalf("repeat install: %s %v", again, err)
	}
	if _, err := Resolve(store, "1.2.4", pin); err == nil {
		t.Fatal("accepted another version")
	}
	if _, err := Resolve(store, "../1.2.3", pin); err == nil {
		t.Fatal("accepted path in version")
	}
	name := filepath.Base(path)
	write(t, pin, []byte(strings.Replace(string(data), name, name+"-other", 1)))
	if _, err := Resolve(store, version, pin); err == nil || !strings.Contains(err.Error(), "expected manifest") {
		t.Fatalf("wrong platform: %v", err)
	}
	write(t, pin, data)
	write(t, path, []byte("local edit"))
	if _, err := Install(dir, store, version, pin); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("local edit: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "local edit" {
		t.Fatal("lost edit")
	}
	write(t, filepath.Join(dir, name), []byte("tampered"))
	write(t, filepath.Join(dir, "SHA256SUMS"), manifest(name, []byte("tampered")))
	empty := t.TempDir()
	if _, err := Install(dir, empty, version, pin); err == nil {
		t.Fatal("trusted replacement checksum beside artifact")
	}
	if files, err := os.ReadDir(empty); err != nil || len(files) != 0 {
		t.Fatal("published bad bytes")
	}
}

func TestNoFallback(t *testing.T) {
	store := t.TempDir()
	name, err := artifact("1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	data := []byte("fake")
	pin := filepath.Join(bin, "trusted")
	write(t, pin, manifest(name, data))
	write(t, filepath.Join(bin, "leftlane"), data)
	write(t, filepath.Join(bin, name), data)
	reject := func() {
		t.Helper()
		if path, err := Resolve(store, "1.2.3", pin); path != "" || err == nil || !strings.Contains(err.Error(), "previous pin") {
			t.Fatalf("expected recovery, got %q %v", path, err)
		}
	}
	reject()
	if err := os.Symlink(filepath.Join(bin, name), filepath.Join(store, name)); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.Symlink(bin, filepath.Join(store, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(filepath.Join(store, "link"), "1.2.3", pin); err == nil {
		t.Fatal("followed store link")
	}
}

func TestInterruptedPublication(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "previous")
	write(t, old, []byte("still here"))
	fault := errors.New("interrupted")
	src := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(fault))
	if err := publish(filepath.Join(dir, "next"), src); !errors.Is(err, fault) {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal("partial install left behind")
	}
	if err := publish(old, strings.NewReader("new")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("replaced existing path: %v", err)
	}
	if got, err := os.ReadFile(old); err != nil || string(got) != "still here" {
		t.Fatal("previous executable changed")
	}
}
