package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/arnelkujevic/leftlane/internal/runner"
)

func work(args []string, out io.Writer) error {
	switch args[0] {
	case "time":
		if len(args) == 1 {
			fmt.Fprintln(out, time.Now().Unix())
			return nil
		}
		if len(args) == 2 && args[1] == "ms" {
			fmt.Fprintln(out, time.Now().UnixMilli())
			return nil
		}
	case "budget":
		if len(args) == 2 {
			n, err := runner.ParseBudget(args[1])
			if err != nil {
				return err
			}
			fmt.Fprintln(out, n)
			return nil
		}
	case "record":
		if len(args) == 12 {
			return recordRun(args[1:])
		}
	case "patch-paths":
		if len(args) == 4 {
			return patchPaths(args[1], args[2], args[3], out)
		}
	case "status":
		if len(args) == 3 {
			raw, err := exec.Command("git", "-C", args[1], "status", "--porcelain=v1", "-z", "--untracked-files=all").Output()
			if err != nil {
				return err
			}
			return statusPaths(raw, args[2], out)
		}
	case "subject":
		if len(args) == 2 {
			b, err := io.ReadAll(os.Stdin)
			if err != nil {
				return err
			}
			_, err = io.WriteString(out, subject(string(b), args[1]))
			return err
		}
	case "excerpt":
		if len(args) == 1 {
			data, err := io.ReadAll(io.LimitReader(os.Stdin, 4001))
			if err != nil {
				return err
			}
			if len(data) > 4000 {
				data = append(data[:4000], "\n[truncated]\n"...)
			}
			_, err = out.Write(data)
			return err
		}
	}
	return fmt.Errorf("invalid arguments for upkeep %s", args[0])
}

func recordRun(a []string) error {
	now := time.Now().Unix()
	stamps := [5]int64{0, 0, now, 0, now}
	for i, s := range a[4:9] {
		if s == "" && i >= 2 {
			continue
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return err
		}
		stamps[i] = n
	}
	review := int64(0)
	if stamps[3] != 0 {
		review = stamps[4] - stamps[3]
	}
	return runner.RecordReceipt(a[0], runner.Receipt{
		UTC: time.Unix(stamps[0], 0), Job: a[1], Number: a[2], Outcome: a[3],
		Seconds: now - stamps[0], FirstSeconds: stamps[2] - stamps[1], ReviewSeconds: review,
		Important: a[9], Kept: a[10],
	})
}

func statusPaths(data []byte, mode string, out io.Writer) error {
	var count int
	for len(data) > 0 {
		row, rest, ok := bytes.Cut(data, []byte{0})
		if !ok || len(row) < 4 || row[2] != ' ' {
			return fmt.Errorf("invalid git status entry")
		}
		data = rest
		xy := string(row[:2])
		count++
		if mode == "all" || mode == "nondeleted" && xy != " D" && xy != "D " && xy != "DD" {
			if _, err := fmt.Fprintf(out, "%s\x00", row[3:]); err != nil {
				return err
			}
		}
		if strings.ContainsAny(xy, "RC") {
			old, rest, ok := bytes.Cut(data, []byte{0})
			if !ok || len(old) == 0 {
				return fmt.Errorf("missing rename source")
			}
			data = rest
			if mode == "all" {
				if _, err := fmt.Fprintf(out, "%s\x00", old); err != nil {
					return err
				}
			}
		}
	}
	if mode == "count" {
		_, err := fmt.Fprintln(out, count)
		return err
	}
	if mode != "all" && mode != "nondeleted" {
		return fmt.Errorf("invalid status mode")
	}
	return nil
}

func subject(text, mode string) string {
	var first string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		hashes := strings.TrimLeft(line, "#")
		n := len(line) - len(hashes)
		if line == "" || mode == "job" && n > 0 && n <= 6 && (hashes == "" || hashes[0] == ' ' || hashes[0] == '\t') {
			if first != "" {
				break
			}
			continue
		}
		if first != "" && (strings.Trim(line, "-") == "" || strings.Trim(line, "=") == "") {
			first = ""
			continue
		}
		if first == "" {
			first = line
		}
		if mode != "job" {
			break
		}
	}
	chars := []rune(first)
	return string(chars[:min(72, len(chars))])
}

// Let Git decode quoted paths, binary patches and renames without changing the project's index or object store.
func patchPaths(base, patch, mode string, out io.Writer) error {
	dir, err := os.MkdirTemp("", "recovery-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	objects, err := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-path", "objects").Output()
	if err != nil {
		return err
	}
	env := append(os.Environ(), "GIT_INDEX_FILE="+dir+"/index", "GIT_OBJECT_DIRECTORY="+dir, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+strconv.Quote(strings.TrimSuffix(string(objects), "\n")))
	run := func(dst io.Writer, args ...string) error {
		cmd := exec.Command("git", args...)
		cmd.Env = env
		cmd.Stdout = dst
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	if err := run(nil, "read-tree", base); err != nil {
		return err
	}
	if err := run(nil, "apply", "--cached", "--whitespace=nowarn", "--", patch); err != nil {
		return err
	}
	args := []string{"diff", "--cached", "--no-renames", "--name-only", "-z", base}
	if mode == "nondeleted" {
		args = append(args, "--diff-filter=d")
	} else if mode != "all" {
		return fmt.Errorf("invalid patch mode")
	}
	return run(out, args...)
}
