package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/proc"
	"github.com/arnelkujevic/leftlane/internal/publication"
	"github.com/arnelkujevic/leftlane/internal/ticket"
)

func runPublication(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: leftlane publication <lock|reconcile> [flags]")
		return 2
	}
	switch args[0] {
	case "lock":
		var path, guard, action string
		var pid int
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "--path":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "publication lock: --path requires a file")
					return 2
				}
				i++
				path = args[i]
			case "--guard":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "publication lock: --guard requires a file")
					return 2
				}
				i++
				guard = args[i]
			case "--pid":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "publication lock: --pid requires an integer")
					return 2
				}
				i++
				n, err := strconv.Atoi(args[i])
				if err != nil || n <= 0 {
					fmt.Fprintln(stderr, "publication lock: --pid requires a positive integer")
					return 2
				}
				pid = n
			case "--action":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "publication lock: --action requires acquire or release")
					return 2
				}
				i++
				action = args[i]
			default:
				fmt.Fprintf(stderr, "publication lock: unknown flag %s\n", args[i])
				return 2
			}
		}
		if path == "" || guard == "" || pid == 0 || (action != "acquire" && action != "release") {
			fmt.Fprintln(stderr, "usage: leftlane publication lock --path FILE --guard FILE --pid N --action acquire|release")
			return 2
		}
		var err error
		if action == "acquire" {
			err = publication.AcquireLock(path, guard, pid)
		} else {
			err = publication.ReleaseLock(path, guard, pid)
		}
		if err != nil {
			if err == publication.ErrLocked {
				return 3
			}
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		return 0

	case "reconcile":
		var branch, revision string
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "--branch":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "publication reconcile: --branch requires a value")
					return 2
				}
				i++
				branch = args[i]
			case "--revision":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "publication reconcile: --revision requires a SHA")
					return 2
				}
				i++
				revision = args[i]
			default:
				fmt.Fprintf(stderr, "publication reconcile: unknown flag %s\n", args[i])
				return 2
			}
		}
		if branch == "" || revision == "" {
			fmt.Fprintln(stderr, "usage: leftlane publication reconcile --branch NAME --revision SHA")
			return 2
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		res, err := publication.ReconcileDraftHistory(data, branch, revision)
		if err != nil || res.Outcome == publication.ReconcileAmbiguous {
			return 1
		}
		if res.Outcome == publication.ReconcilePublished {
			fmt.Fprintf(stdout, "%d\n", res.PRNumber)
			return 0
		}
		fmt.Fprintln(stdout, "none")
		return 0

	default:
		fmt.Fprintf(stderr, "publication: unknown subcommand %s\n", args[0])
		return 2
	}
}

func (c *ticketRemote) RemoteTip(branch string) (string, error) {
	b, err := gitOutput(c.repo, "ls-remote", "--refs", "origin", "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	tip, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\t")
	return tip, nil
}

func (*ticketRemote) ListDraftHistory(string) ([]byte, error) {
	return nil, errors.New("inspect pending")
}

func (c *ticketRemote) IsAncestor(base, revision string) bool {
	cmd := proc.Command("git", "merge-base", "--is-ancestor", base, revision)
	cmd.Dir = c.repo
	return cmd.Run() == nil
}

func (c *ticketRemote) CheckProtectedPaths(base, revision string) ([]string, error) {
	diff, err := gitOutput(c.repo, "diff", "--no-renames", "--name-only", "-z", base, revision)
	if err != nil {
		return nil, err
	}
	return ticket.MatchProtectedPaths(c.body, ticket.ParseNULPaths(diff))
}

func (c *ticketRemote) RunCheck(ctx context.Context, check string) (int, error) {
	_, err := ticketCommand(ctx, c.checkDir, cleanTicketCheckEnv(os.Environ()), "sh", check)
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), err
	}
	return 1, err
}

func (c *ticketRemote) PushBranch(branch, leasePrevious, revision string) error {
	args := []string{"push"}
	if leasePrevious != "" {
		args = append(args, "--force-with-lease=refs/heads/"+branch+":"+leasePrevious)
	}
	args = append(args, "origin", revision+":refs/heads/"+branch)
	_, err := gitOutput(c.repo, args...)
	return err
}

func (c *ticketRemote) CreateDraft(branch, title, body string) (int, error) {
	path := filepath.Join(c.gitDir, fmt.Sprintf("upkeep-body-%s-%d", strings.ReplaceAll(branch, "/", "-"), os.Getpid()))
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		return 0, err
	}
	defer func() { _ = os.Remove(path) }()
	_, err := ticketCommand(context.Background(), c.repo, os.Environ(), "gh", "pr", "create", "--draft", "--head", branch, "--title", title, "--body-file", path)
	return 0, err
}
