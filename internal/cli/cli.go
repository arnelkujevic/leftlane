package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/arnelkujevic/leftlane/internal/limit"
)

// Version matches the repository VERSION file.
var Version = "0.3.0"

const usage = "usage: leftlane <version|help|limit <seconds> <command> [argument ...]>\n"

// Run executes the Leftlane CLI with args, writing output to stdout/stderr.
// It returns 0 on success and 2 on invalid usage, with no side effects.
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
	case "limit":
		if len(args) < 3 {
			fmt.Fprintf(stderr, "limit requires seconds and a command\n%s", usage)
			return 2
		}
		secs, err := limit.ParseSeconds(args[1])
		if err != nil {
			fmt.Fprintf(stderr, "%v\n%s", err, usage)
			return 2
		}
		return limit.Run(secs, args[2:], limit.Options{Stdin: os.Stdin, Stdout: stdout, Stderr: stderr})
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n%s", args[0], usage)
		return 2
	}
}
