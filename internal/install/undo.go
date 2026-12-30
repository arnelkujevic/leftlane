package install

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/snapshot"
)

func (u update) undo(kit string) error {
	journal, err := read(filepath.Join(u.save, "list"))
	if err != nil {
		return fmt.Errorf("no update to take back in this clone: %w", err)
	}
	inventory, err := snapshot.Inventory(kit)
	if err != nil {
		return err
	}
	allowed := map[string]bool{list: true}
	for _, rel := range inventory {
		allowed[rel] = true
	}
	var changes []change
	changed, replaced := false, false
	for _, line := range strings.Split(strings.TrimSuffix(string(journal.data), "\n"), "\n") {
		fields := strings.SplitN(line, " ", 3)
		if len(fields) != 3 || !allowed[fields[2]] {
			return errors.New("invalid update journal")
		}
		old, new, rel := fields[0], fields[1], fields[2]
		delete(allowed, rel)
		path, err := target(u.root, rel)
		if err != nil {
			return err
		}
		cur, err := read(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if old == "-" {
			if os.IsNotExist(err) {
				continue
			}
			if err != nil || blob(cur.data, len(new)) != new {
				fmt.Fprintln(u.out, "changed since the update:", rel)
				changed = true
				continue
			}
			changes = append(changes, change{rel: rel, old: old, new: new, before: cur, beforeExists: true, afterExists: false})
			continue
		}
		was := err == nil && blob(cur.data, len(old)) == old
		if !was {
			replaced = true
			if err != nil || blob(cur.data, len(new)) != new {
				fmt.Fprintln(u.out, "changed since the update:", rel)
				changed = true
				continue
			}
		}
		backup, err := target(filepath.Join(u.save, "old"), rel)
		if err != nil {
			return err
		}
		before, err := read(backup)
		if err != nil {
			return err
		}
		if blob(before.data, len(old)) != old {
			return fmt.Errorf("damaged backup: %s", rel)
		}
		changes = append(changes, change{rel: rel, old: old, new: new, before: cur, after: before, beforeExists: true, afterExists: true})
	}
	if changed {
		return fmt.Errorf("Nothing was taken back. The files from before the update are in %s/old. Copy yours from there, or undo your edit, and run this again.", u.save)
	}
	if allowed[list] {
		return errors.New("missing manifest in update journal")
	}
	if _, err := os.Stat(filepath.Join(u.save, "unfinished")); !replaced && err != nil {
		return errors.New("nothing to do, every file here is as before the update")
	}
	for _, c := range changes {
		if err := u.replace(c); err != nil {
			return err
		}
		fmt.Fprintln(u.out, "back    ", c.rel)
	}
	if err := u.hooks(changes); err != nil {
		return err
	}
	return os.RemoveAll(u.save)
}

func (u update) hooks(changes []change) error {
	if _, err := git(u.root, "config", "core.hooksPath"); err == nil {
		fmt.Fprintln(u.out, "yours    core.hooksPath is set, look at the hooks there yourself")
		return nil
	} else {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return err
		}
	}
	hooks, err := git(u.root, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		return err
	}
	if info, err := os.Lstat(hooks); os.IsNotExist(err) {
		return nil
	} else if err != nil || !info.IsDir() {
		return fmt.Errorf("unsafe hooks directory %s", hooks)
	}
	for _, c := range changes {
		if !strings.HasPrefix(c.rel, ".githooks/") {
			continue
		}
		path := filepath.Join(hooks, filepath.Base(c.rel))
		active, err := read(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || blob(active.data, len(c.new)) != c.new {
			if err != nil || blob(active.data, len(c.old)) != c.old {
				fmt.Fprintf(u.out, "yours    %s (not from Leftlane alone, look at it yourself)\n", path)
			}
			continue
		}
		if err := put(path, c.after); err != nil {
			return err
		}
		fmt.Fprintln(u.out, "back    ", path)
	}
	return nil
}
