package install

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/snapshot"
)

// Match Git blob IDs in existing manifests and backup journals without a process per file.
func blob(data []byte, size int) string {
	header := fmt.Sprintf("blob %d\x00", len(data))
	if size == 64 {
		return fmt.Sprintf("%x", sha256.Sum256(append([]byte(header), data...)))
	}
	return fmt.Sprintf("%x", sha1.Sum(append([]byte(header), data...)))
}

func git(root string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.Output()
	return strings.TrimSuffix(string(out), "\n"), err
}

type change struct {
	rel, old, new string
	before, after file
	beforeExists, afterExists bool
}

type update struct {
	root, save string
	out        io.Writer
}

func Update(kit, project string, undo bool, out io.Writer) error {
	root, err := filepath.Abs(project)
	if err != nil {
		return err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	path, err := target(root, list)
	if err != nil {
		return err
	}
	prev, err := read(path)
	if err != nil {
		return &snapshot.UsageError{Msg: "expected .agents/installed in " + root}
	}
	if !bytes.HasPrefix(prev.data, []byte("Leftlane ")) {
		return fmt.Errorf("invalid %s header", list)
	}
	dir, err := git(root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return fmt.Errorf("find project Git directory: %w", err)
	}
	prefix, err := git(root, "rev-parse", "--show-prefix")
	if err != nil {
		return err
	}
	save := filepath.Join(dir, "leftlane-update-"+blob([]byte(prefix+"\n"), 40)[:12])
	u := update{root, save, out}
	if info, err := os.Lstat(save); err == nil && !info.IsDir() {
		return fmt.Errorf("unsafe backup %s", save)
	}
	if undo {
		return u.undo(kit)
	}
	if _, err := os.Lstat(filepath.Join(save, "unfinished")); err == nil {
		return fmt.Errorf("the last update broke off, take it back first: sh %q --undo %q", filepath.Join(kit, "update.sh"), root)
	} else if !os.IsNotExist(err) {
		return err
	}
	next, err := snapshot.Build(kit, root)
	if err != nil {
		return err
	}
	hashes := map[string]string{}
	lines := strings.Split(strings.TrimSuffix(string(next), "\n"), "\n")
	for _, line := range lines[1:] {
		hash, rel, _ := strings.Cut(line, " ")
		hashes[rel] = hash
	}
	oldPaths := map[string]bool{}
	var changes []change
	for _, line := range strings.Split(strings.TrimSuffix(string(prev.data), "\n"), "\n")[1:] {
		old, rel, ok := strings.Cut(line, " ")
		if !ok {
			return fmt.Errorf("invalid installation entry")
		}
		oldPaths[rel] = true
		new, ok := hashes[rel]
		if !ok {
			continue
		}
		delete(hashes, rel)
		dest, err := target(root, rel)
		if err != nil {
			return err
		}
		cur, err := read(dest)
		if err != nil {
			return err
		}
		switch {
		case blob(cur.data, len(old)) != old:
			fmt.Fprintf(out, "kept     %s (changed by this project)\\n", rel)
		case old == new:
			fmt.Fprintf(out, "same     %s\\n", rel)
		default:
			src, err := read(filepath.Join(kit, rel))
			if err != nil {
				return err
			}
			if blob(src.data, len(new)) != new {
				return fmt.Errorf("kit changed while planning %s", rel)
			}
			changes = append(changes, change{rel: rel, old: old, new: new, before: cur, after: src, beforeExists: true, afterExists: true})
		}
	}
	inventory, err := snapshot.Inventory(kit)
	if err != nil {
		return err
	}
	additions := map[string]string{}
	for _, rel := range inventory {
		if oldPaths[rel] || (rel != ".github/workflows/copilot-setup-steps.yml" && rel != ".github/agents/maintainer.agent.md" && rel != ".github/copilot-instructions.md") {
			continue
		}
		dest, err := target(root, rel)
		if err != nil {
			return err
		}
		if _, err := os.Lstat(dest); err == nil {
			fmt.Fprintf(out, "kept     %s (already exists)\\n", rel)
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		src, err := read(filepath.Join(kit, rel))
		if err != nil {
			return err
		}
		new := blob(src.data, 40)
		additions[rel] = new
		hashes[rel] = new
		changes = append(changes, change{rel: rel, old: "-", new: new, after: src, beforeExists: false, afterExists: true})
	}
	if len(additions) > 0 {
		var manifest strings.Builder
		fmt.Fprintf(&manifest, "%s\\n", lines[0])
		for _, rel := range inventory {
			if hash, ok := hashes[rel]; ok {
				fmt.Fprintf(&manifest, "%s %s\\n", hash, rel)
			}
		}
		next = []byte(manifest.String())
	}
	if len(changes) == 0 && bytes.Equal(prev.data, next) {
		return nil
	}
	changes = append(changes, change{rel: list, old: blob(prev.data, 40), new: blob(next, 40), before: prev, after: file{next, 0600}, beforeExists: true, afterExists: true})
	if err := u.backup(changes); err != nil {
		return err
	}
	for _, c := range changes {
		if err := u.replace(c); err != nil {
			return fmt.Errorf("%w; broke off, take it back: sh %q --undo %q", err, filepath.Join(kit, "update.sh"), root)
		}
		if c.rel != list {
			fmt.Fprintf(out, "updated  %s\n", c.rel)
		}
	}
	return os.Remove(filepath.Join(save, "unfinished"))
}

func (u update) replace(c change) error {
	path, err := target(u.root, c.rel)
	if err != nil {
		return err
	}
	if c.afterExists {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
	}
	current, err := read(path)
	if !c.beforeExists {
		if !os.IsNotExist(err) {
			return fmt.Errorf("changed during update: %s", c.rel)
		}
	} else if err != nil || !bytes.Equal(current.data, c.before.data) || current.mode != c.before.mode {
		return fmt.Errorf("changed during update: %s", c.rel)
	}
	if !c.afterExists {
		if os.IsNotExist(err) {
			return nil
		}
		return os.Remove(path)
	}
	return put(path, c.after)
}

func (u update) backup(changes []change) error {
	tmp, err := os.MkdirTemp(filepath.Dir(u.save), "leftlane-new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var journal bytes.Buffer
	for _, c := range changes {
		if c.beforeExists {
			path := filepath.Join(tmp, "old", c.rel)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return err
			}
			if err := put(path, c.before); err != nil {
				return err
			}
		}
		fmt.Fprintf(&journal, "%s %s %s\n", c.old, c.new, c.rel)
	}
	if err := os.WriteFile(filepath.Join(tmp, "list"), journal.Bytes(), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "unfinished"), nil, 0600); err != nil {
		return err
	}
	previous := tmp + ".previous"
	if err := os.Rename(u.save, previous); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(tmp, u.save); err != nil {
		os.Rename(previous, u.save)
		return err
	}
	return os.RemoveAll(previous)
}
