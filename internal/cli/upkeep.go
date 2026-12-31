package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/arnelkujevic/leftlane/internal/upkeep"
)

func runUpkeep(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: leftlane upkeep <ticket|cleanup|prioritize-prs|split-parse> [argument]")
		return 2
	}
	switch args[0] {
	case "ticket":
		return runUpkeepTicket(args[1:], stdout, stderr)
	case "cleanup":
		return runUpkeepCleanup(args[1:], stdout, stderr)
	case "time", "budget", "record", "status", "patch-paths", "subject", "excerpt":
		if err := work(args, stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "prioritize-prs":
		var owner string
		for i := 1; i < len(args); i++ {
			if args[i] == "--owner" && i+1 < len(args) {
				i++
				owner = args[i]
			} else {
				fmt.Fprintf(stderr, "upkeep prioritize-prs: unknown flag %s\n", args[i])
				return 2
			}
		}
		if owner == "" {
			fmt.Fprintln(stderr, "usage: leftlane upkeep prioritize-prs --owner LOGIN")
			return 2
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		items, err := upkeep.PrioritizePRsJSON(data, owner)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		for _, it := range items {
			fmt.Fprintf(stdout, "%d %s %s\n", it.Number, it.Head, it.Kind)
		}
		return 0

	case "split-parse":
		var dir string
		for i := 1; i < len(args); i++ {
			if args[i] == "--dir" && i+1 < len(args) {
				i++
				dir = args[i]
			} else {
				fmt.Fprintf(stderr, "upkeep split-parse: unknown flag %s\n", args[i])
				return 2
			}
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		tasks, err := upkeep.ParseTasks(string(data))
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		if dir != "" && len(tasks) > 0 {
			if err := upkeep.SaveSplitState(dir, tasks); err != nil {
				fmt.Fprintf(stderr, "%v\n", err)
				return 1
			}
		}
		for _, t := range tasks {
			fmt.Fprintln(stdout, t.Title)
		}
		return 0

	default:
		fmt.Fprintf(stderr, "upkeep: unknown subcommand %s\n", args[0])
		return 2
	}
}
