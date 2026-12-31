package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/arnelkujevic/leftlane/internal/dist"
)

func runRelease(args []string, stdout, stderr io.Writer) int {
	switch {
	case len(args) == 2 && args[0] == "build":
		artifacts, err := dist.BuildRelease(dist.ReleaseOptions{ExpectedVersion: Version, OutputDir: args[1]})
		if err != nil {
			fmt.Fprintf(stderr, "release: %v\n", err)
			return 1
		}
		for _, artifact := range artifacts {
			fmt.Fprintf(stdout, "%s %s\n", artifact.SHA256, artifact.Name)
		}
		return 0
	case len(args) == 4 && args[0] == "pin":
		if args[1] != Version {
			fmt.Fprintf(stderr, "release: pin version %s does not match %s\n", args[1], Version)
			return 1
		}
		if err := dist.WritePin(args[1], args[2], args[3]); err != nil {
			fmt.Fprintf(stderr, "release: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, args[3])
		return 0
	case len(args) > 0 && args[0] == "--dry-run":
		return runReleaseDryRun(args, stdout, stderr)
	default:
		fmt.Fprintln(stderr, "usage: leftlane release build OUTPUT | pin VERSION SHA256SUMS OUTPUT | --dry-run [flags]")
		return 2
	}
}

func runReleaseDryRun(args []string, stdout, stderr io.Writer) int {
	var opts dist.ReleaseOptions
	for i := 1; i < len(args); i++ {
		switch args[i] {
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
