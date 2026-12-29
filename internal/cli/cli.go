package cli

import (
	"fmt"
	"io"
)

// Version matches the repository VERSION file.
var Version = "0.3.0"

const usage = "usage: leftlane <version|help|goals [dir]>\n"

// Run executes the Leftlane CLI with args, writing output to stdout/stderr.
// It returns 0 on success, 1 when a required proof path is missing, and 2 on invalid usage, with no side effects.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version", "-v", "--version":
		if len(args) != 1 {
			fmt.Fprintf(stderr, "version takes no arguments\n%s", usage)
			return 2
		}
		fmt.Fprintf(stdout, "%s\n", Version)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "goals":
		if len(args) > 2 {
			fmt.Fprintf(stderr, "goals accepts at most one directory\n%s", usage)
			return 2
		}
		dir := "."
		if len(args) == 2 {
			dir = args[1]
		}
		return runGoals(dir, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n%s", args[0], usage)
		return 2
	}
}
