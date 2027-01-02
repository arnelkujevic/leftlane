package install

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/snapshot"
)

const list = ".agents/installed"

type file struct {
	data []byte
	mode os.FileMode
}

func read(path string) (file, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return file{}, err
	}
	if !info.Mode().IsRegular() {
		return file{}, fmt.Errorf("expected a regular file: %s", path)
	}
	data, err := os.ReadFile(path)
	return file{data, info.Mode().Perm()}, err
}

// Keep a project-local leaf link intact. Never follow redirected directories.
func target(root, rel string) (string, error) {
	if !filepath.IsLocal(rel) || rel == "." || filepath.Clean(rel) != rel {
		return "", fmt.Errorf("invalid path %q", rel)
	}
	path := filepath.Join(root, rel)
	for dir := filepath.Dir(path); dir != root; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("unsafe directory %s", dir)
		}
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	dest, err := filepath.Rel(root, resolved)
	if err != nil || !filepath.IsLocal(dest) || dest == ".git" || strings.HasPrefix(dest, ".git/") || dest == "scripts/check.sh" || dest == "scripts/try.sh" || dest == list || rel == list {
		return "", fmt.Errorf("unsafe link %s", path)
	}
	return resolved, nil
}

func put(path string, f file) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".leftlane-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(f.data); err == nil {
		err = tmp.Chmod(f.mode)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Setup adds missing baseline files. Client configuration stays opt-in.
func Setup(kit, project string) error {
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	record, err := target(root, list)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(record); err == nil {
		return fmt.Errorf("already installed in %s, use update", root)
	} else if !os.IsNotExist(err) {
		return err
	}
	inventory, err := snapshot.Inventory(kit)
	if err != nil {
		return err
	}
	type addition struct {
		path string
		src  file
	}
	var add []addition
	for _, rel := range inventory {
		switch strings.SplitN(rel, "/", 2)[0] {
		case "leftlane", "leftlane.pin", "leftlane.json", "scripts", ".agents", ".githooks", ".github":
		default:
			continue
		}
		path, err := target(root, rel)
		if err != nil {
			return err
		}
		if _, err = os.Lstat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		src, err := read(filepath.Join(kit, rel))
		if err != nil {
			return err
		}
		add = append(add, addition{path, src})
	}
	for _, a := range add {
		if err := os.MkdirAll(filepath.Dir(a.path), 0755); err != nil {
			return err
		}
		f, err := os.CreateTemp(filepath.Dir(a.path), ".setup-")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		if _, err = f.Write(a.src.data); err == nil {
			err = f.Chmod(a.src.mode)
		}
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		if err := os.Link(f.Name(), a.path); err != nil {
			return err
		}
	}
	return snapshot.Write(kit, root)
}
