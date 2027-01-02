package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/arnelkujevic/leftlane/internal/publication"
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
