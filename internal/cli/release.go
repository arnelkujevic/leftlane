package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/arnelkujevic/leftlane/internal/dist"
)

func runRelease(args []string, stdout, stderr io.Writer) int {
	dryRun := false
	var opts dist.ReleaseOptions
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dry-run":
			dryRun = true
		case "--repo":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "release: --repo requires a directory")
				return 2
			}
			i++
			opts.RepoDir = args[i]
		case "--version":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "release: --version requires a value")
				return 2
			}
			i++
			opts.ExpectedVersion = args[i]
		case "--revision":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "release: --revision requires a SHA")
				return 2
			}
			i++
			opts.ExpectedRevision = args[i]
		default:
			fmt.Fprintf(stderr, "release: unknown flag %s\n", args[i])
			return 2
		}
	}
	if !dryRun {
		fmt.Fprintln(stderr, "usage: leftlane release --dry-run [--repo DIR] [--version V] [--revision SHA]")
		return 2
	}
	m, stageDir, err := dist.DryRunRelease(opts)
	if err != nil {
		fmt.Fprintf(stderr, "release: %v\n", err)
		return 1
	}
	defer os.RemoveAll(stageDir)
	if err := dist.VerifyStagedCandidate(stageDir); err != nil {
		fmt.Fprintf(stderr, "release: %v\n", err)
		return 1
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	_, _ = stdout.Write(append(b, '\n'))
	return 0
}
