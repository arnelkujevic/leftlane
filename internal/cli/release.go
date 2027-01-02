package cli

import (
	"fmt"
	"io"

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
	default:
		return releaseUsage(stderr)
	}
}

func releaseFailure(stderr io.Writer, format string, args ...any) int {
	_, _ = fmt.Fprintf(stderr, format, args...)
	return 1
}

func releaseUsage(stderr io.Writer) int {
	_, _ = fmt.Fprintln(stderr, "usage: leftlane release build OUTPUT | pin VERSION SHA256SUMS OUTPUT")
	return 2
}
