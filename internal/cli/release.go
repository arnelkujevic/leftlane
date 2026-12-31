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
			return releaseFailure(stderr, "release: %v\n", err)
		}
		for _, artifact := range artifacts {
			if _, err := fmt.Fprintf(stdout, "%s %s\n", artifact.SHA256, artifact.Name); err != nil {
				return 1
			}
		}
		return 0
	case len(args) == 4 && args[0] == "pin":
		if args[1] != Version {
			return releaseFailure(stderr, "release: pin version %s does not match %s\n", args[1], Version)
		}
		if err := dist.WritePin(args[1], args[2], args[3]); err != nil {
			return releaseFailure(stderr, "release: %v\n", err)
		}
		if _, err := fmt.Fprintln(stdout, args[3]); err != nil {
			return 1
		}
		return 0
	case len(args) > 0 && args[0] == "--dry-run":
		return runReleaseDryRun(args, stdout, stderr)
	default:
		return releaseUsage(stderr)
	}
}

func runReleaseDryRun(args []string, stdout, stderr io.Writer) int {
	var opts dist.ReleaseOptions
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--repo":
			if i+1 >= len(args) {
				return releaseMessage(stderr, 2, "release: --repo requires a directory\n")
			}
			i++
			opts.RepoDir = args[i]
		case "--version":
			if i+1 >= len(args) {
				return releaseMessage(stderr, 2, "release: --version requires a value\n")
			}
			i++
			opts.ExpectedVersion = args[i]
		case "--revision":
			if i+1 >= len(args) {
				return releaseMessage(stderr, 2, "release: --revision requires a SHA\n")
			}
			i++
			opts.ExpectedRevision = args[i]
		default:
			return releaseMessage(stderr, 2, "release: unknown flag %s\n", args[i])
		}
	}
	m, stageDir, err := dist.DryRunRelease(opts)
	if err != nil {
		return releaseFailure(stderr, "release: %v\n", err)
	}
	defer func() { _ = os.RemoveAll(stageDir) }()
	if err := dist.VerifyStagedCandidate(stageDir); err != nil {
		return releaseFailure(stderr, "release: %v\n", err)
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if _, err := stdout.Write(append(b, '\n')); err != nil {
		return 1
	}
	return 0
}

func releaseFailure(stderr io.Writer, format string, args ...any) int {
	return releaseMessage(stderr, 1, format, args...)
}

func releaseMessage(stderr io.Writer, status int, format string, args ...any) int {
	if _, err := fmt.Fprintf(stderr, format, args...); err != nil {
		return status
	}
	return status
}

func releaseUsage(stderr io.Writer) int {
	return releaseMessage(stderr, 2, "usage: leftlane release build OUTPUT | pin VERSION SHA256SUMS OUTPUT | --dry-run [flags]\n")
}
