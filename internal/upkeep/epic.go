// Package upkeep coordinates ticket/cleanup/dry-run/review-preflight dispatch,
// PR repair/review prioritization, and resumable epic splitting.
package upkeep

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// EpicTask is a single child task parsed from a writer's epic split reply.
type EpicTask struct {
	Title string
	Body  string
}

// ChildRef identifies a created GitHub child issue.
type ChildRef struct {
	Number int
	ID     int64
}

// SplitClient abstracts GitHub operations required for resumable epic splitting.
type SplitClient interface {
	CreateChildIssue(title, body string) (ChildRef, error)
	FindChildByTitle(parentIssue int, title string) (ChildRef, bool, error)
	HasSubIssueLink(parentIssue int, childID int64) (bool, error)
	LinkSubIssue(parentIssue int, childID int64) error
	HasBlockedByEdge(childNumber int, blockerID int64) (bool, error)
	AddBlockedByEdge(childNumber int, blockerID int64) error
}

var (
	taskHeaderRe  = regexp.MustCompile(`^Task: +(.+)$`)
	doneWhenSecRe = regexp.MustCompile(`(?ms)^### Done when[^\n]*\n(.*?)(?:^### |\z)`)
)

// ParseTasks extracts ordered Task blocks and requires every task to include a
// non-empty "### Done when" section.
func ParseTasks(answer string) ([]EpicTask, error) {
	var tasks []EpicTask
	var curTitle string
	var curBody strings.Builder
	flush := func() {
		if curTitle != "" {
			tasks = append(tasks, EpicTask{
				Title: curTitle,
				Body:  curBody.String(),
			})
			curTitle = ""
			curBody.Reset()
		}
	}
	for _, line := range strings.Split(answer, "\n") {
		if m := taskHeaderRe.FindStringSubmatch(line); m != nil {
			flush()
			curTitle = strings.TrimSpace(m[1])
			continue
		}
		if curTitle != "" {
			curBody.WriteString(line)
			curBody.WriteByte('\n')
		}
	}
	flush()
	if len(tasks) == 0 {
		return nil, nil
	}
	for _, t := range tasks {
		m := doneWhenSecRe.FindStringSubmatch(t.Body)
		if m == nil || strings.TrimSpace(m[1]) == "" {
			return nil, fmt.Errorf(`a task without "Done when", nothing was created: %s`, t.Title)
		}
	}
	return tasks, nil
}

// SaveSplitState writes parsed tasks atomically into splitDir (task-001, task-002, ...).
func SaveSplitState(splitDir string, tasks []EpicTask) error {
	newDir := splitDir + ".new"
	_ = os.RemoveAll(newDir)
	if err := os.MkdirAll(newDir, 0o700); err != nil {
		return err
	}
	for i, t := range tasks {
		name := fmt.Sprintf("task-%03d", i+1)
		content := t.Title + "\n" + t.Body
		if err := os.WriteFile(filepath.Join(newDir, name), []byte(content), 0o600); err != nil {
			_ = os.RemoveAll(newDir)
			return err
		}
	}
	_ = os.RemoveAll(splitDir)
	if err := os.Rename(newDir, splitDir); err != nil {
		_ = os.RemoveAll(newDir)
		return err
	}
	return nil
}

// SplitResult reports created tasks and any unfinished task titles.
type SplitResult struct {
	Completed  []string
	Unfinished []string
}

func readChildRef(path string) (ChildRef, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ChildRef{}, false, nil
		}
		return ChildRef{}, false, err
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		return ChildRef{}, false, fmt.Errorf("corrupt child identity file %s", path)
	}
	num, err1 := strconv.Atoi(fields[0])
	id, err2 := strconv.ParseInt(fields[1], 10, 64)
	if err1 != nil || err2 != nil || num <= 0 || id <= 0 {
		return ChildRef{}, false, fmt.Errorf("invalid child identity in %s", path)
	}
	return ChildRef{Number: num, ID: id}, true, nil
}

func writeChildRef(path string, ref ChildRef) error {
	tmp := path + ".tmp"
	content := fmt.Sprintf("%d %d\n", ref.Number, ref.ID)
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// SplitEpic executes resumable epic splitting from splitDir.
// Child identity is recorded in <task>.made before linking or adding dependency
// edges, and interrupted creates/links/edges are reconciled before retrying.
func SplitEpic(parentIssue int, splitDir string, client SplitClient) (SplitResult, error) {
	if client == nil {
		return SplitResult{}, fmt.Errorf("split client is required")
	}
	entries, err := os.ReadDir(splitDir)
	if err != nil {
		return SplitResult{}, err
	}
	var taskFiles []string
	re := regexp.MustCompile(`^task-[0-9]{3}$`)
	for _, e := range entries {
		if !e.IsDir() && re.MatchString(e.Name()) {
			taskFiles = append(taskFiles, e.Name())
		}
	}
	slices.Sort(taskFiles)
	if len(taskFiles) == 0 {
		return SplitResult{}, fmt.Errorf("no task files in %s", splitDir)
	}

	var res SplitResult
	var prevID int64
	failed := false

	for _, name := range taskFiles {
		base := filepath.Join(splitDir, name)
		data, err := os.ReadFile(base)
		if err != nil {
			failed = true
			break
		}
		title, body, _ := strings.Cut(string(data), "\n")
		title = strings.TrimSpace(title)

		madePath := base + ".made"
		ref, hasMade, err := readChildRef(madePath)
		if err != nil {
			failed = true
			break
		}
		if !hasMade {
			// Reconcile an interrupted create before calling CreateChildIssue.
			existing, found, ferr := client.FindChildByTitle(parentIssue, title)
			if ferr != nil {
				failed = true
				break
			}
			if found {
				ref = existing
			} else {
				created, cerr := client.CreateChildIssue(title, body)
				if cerr != nil {
					failed = true
					break
				}
				ref = created
			}
			if err := writeChildRef(madePath, ref); err != nil {
				failed = true
				break
			}
		}

		subPath := base + ".sub"
		if !fileExists(subPath) {
			linked, lerr := client.HasSubIssueLink(parentIssue, ref.ID)
			if lerr != nil {
				failed = true
				break
			}
			if !linked {
				if err := client.LinkSubIssue(parentIssue, ref.ID); err != nil {
					failed = true
					break
				}
			}
			if err := os.WriteFile(subPath, nil, 0o600); err != nil {
				failed = true
				break
			}
		}

		donePath := base + ".done"
		if !fileExists(donePath) {
			if prevID > 0 {
				hasEdge, eerr := client.HasBlockedByEdge(ref.Number, prevID)
				if eerr != nil {
					failed = true
					break
				}
				if !hasEdge {
					if err := client.AddBlockedByEdge(ref.Number, prevID); err != nil {
						failed = true
						break
					}
				}
			}
			if err := os.WriteFile(donePath, nil, 0o600); err != nil {
				failed = true
				break
			}
			res.Completed = append(res.Completed, fmt.Sprintf("#%d is a task of #%d: %s", ref.Number, parentIssue, title))
		}
		prevID = ref.ID
	}

	if !failed {
		_ = os.RemoveAll(splitDir)
		return res, nil
	}
	for _, name := range taskFiles {
		base := filepath.Join(splitDir, name)
		if !fileExists(base + ".done") {
			data, err := os.ReadFile(base)
			if err == nil {
				title, _, _ := strings.Cut(string(data), "\n")
				res.Unfinished = append(res.Unfinished, strings.TrimSpace(title))
			} else {
				res.Unfinished = append(res.Unfinished, name)
			}
		}
	}
	return res, fmt.Errorf("splitting #%d broke off, the next run goes on", parentIssue)
}
