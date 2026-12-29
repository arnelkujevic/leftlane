package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/arnelkujevic/leftlane/internal/land"
)

func runLand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "validate" {
		fmt.Fprintln(stderr, "usage: leftlane land validate --base BRANCH [--head SHA] [--required-check NAME] [--require-approval]")
		return 2
	}
	var base, head, reqCheck string
	requireApproval := false
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--base":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "land validate: --base requires a branch")
				return 2
			}
			i++
			base = args[i]
		case "--head":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "land validate: --head requires a SHA")
				return 2
			}
			i++
			head = args[i]
		case "--required-check":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "land validate: --required-check requires a name")
				return 2
			}
			i++
			reqCheck = args[i]
		case "--require-approval":
			requireApproval = true
		default:
			fmt.Fprintf(stderr, "land validate: unknown flag %s\n", args[i])
			return 2
		}
	}
	if base == "" {
		fmt.Fprintln(stderr, "land validate: --base is required")
		return 2
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	pr, err := land.ParsePRState(data)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if err := land.ValidatePreMerge(pr, base, head, reqCheck, requireApproval); err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "ok")
	return 0
}
