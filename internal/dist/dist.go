// Package dist stages native CLI builds and resolves an explicitly pinned copy.
package dist

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
)

var validVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([+-][A-Za-z0-9.-]+)?$`)

func artifact(version string) (string, error) {
	if !validVersion.MatchString(version) {
		return "", fmt.Errorf("invalid version %q", version)
	}
	return "leftlane-" + version + "-" + runtime.GOOS + "-" + runtime.GOARCH, nil
}

func regular(path string, executable bool) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || executable && info.Mode()&0111 == 0 {
		return nil, fmt.Errorf("expected a regular file with the required permissions at %s", path)
	}
	return os.ReadFile(path)
}

func manifest(name string, data []byte) []byte {
	return fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(data), name)
}

// Stage packages the running build. Keep SHA256SUMS on a trusted channel.
func Stage(parent, version string) (string, error) {
	name, err := artifact(version)
	if err != nil {
		return "", err
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	data, err := regular(exe, true)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(parent, "leftlane-")
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(dir, name), data, 0755); err == nil {
		err = os.WriteFile(filepath.Join(dir, "SHA256SUMS"), manifest(name, data), 0644)
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func directory(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected a directory at %s", dir)
	}
	return nil
}

func verify(dir, version, pin string) (string, []byte, error) {
	name, err := artifact(version)
	if err != nil {
		return "", nil, err
	}
	if err := directory(dir); err != nil {
		return "", nil, err
	}
	trusted, err := regular(pin, false)
	if err != nil {
		return "", nil, err
	}
	if !bytes.HasSuffix(trusted, []byte("  "+name+"\n")) {
		return "", nil, fmt.Errorf("expected manifest for %s", name)
	}
	path, err := filepath.Abs(filepath.Join(dir, name))
	if err != nil {
		return "", nil, err
	}
	data, err := regular(path, true)
	if err != nil {
		return "", nil, err
	}
	if !bytes.Equal(trusted, manifest(name, data)) {
		return "", nil, fmt.Errorf("SHA-256 mismatch for %s", path)
	}
	return path, data, nil
}

// Resolve returns only the native executable named by a separately trusted manifest.
func Resolve(store, version, pin string) (string, error) {
	path, _, err := verify(store, version, pin)
	if err != nil {
		return "", fmt.Errorf("%w. Restore the verified %s package in a clean store or select the previous pin", err, version)
	}
	return path, nil
}

// Install publishes a verified copy without replacing any existing path.
func Install(dir, store, version, pin string) (string, error) {
	src, data, err := verify(dir, version, pin)
	if err != nil {
		return "", fmt.Errorf("%w. Restore the original %s package and trusted manifest", err, version)
	}
	if err := directory(store); err != nil {
		return "", fmt.Errorf("%w. Create a private store first", err)
	}
	dest := filepath.Join(store, filepath.Base(src))
	if _, err := os.Lstat(dest); os.IsNotExist(err) {
		if err := publish(dest, bytes.NewReader(data)); err != nil {
			return "", fmt.Errorf("%w. Retry installation in a writable private store", err)
		}
	}
	return Resolve(store, version, pin)
}

func publish(dest string, src io.Reader) error {
	f, err := os.CreateTemp(filepath.Dir(dest), ".install-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, src)
	if err == nil {
		err = f.Chmod(0755)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// A concurrent install or a local edit must never be overwritten.
	return os.Link(f.Name(), dest)
}
