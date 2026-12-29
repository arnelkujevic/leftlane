package cli

import (
	"fmt"
	"io"

	"github.com/arnelkujevic/leftlane/internal/dist"
)

func runDist(args []string, stdout, stderr io.Writer) int {
	var path string
	var err error
	switch {
	case len(args) == 2 && args[0] == "stage":
		path, err = dist.Stage(args[1], Version)
	case len(args) == 5 && args[0] == "install":
		if args[3] != Version {
			fmt.Fprintf(stderr, "dist: version mismatch. Run the verified %s installer\n", args[3])
			return 1
		}
		path, err = dist.Install(args[1], args[2], args[3], args[4])
	case len(args) == 4 && args[0] == "resolve":
		path, err = dist.Resolve(args[1], args[2], args[3])
	default:
		fmt.Fprintln(stderr, "usage: leftlane dist stage PARENT | install PACKAGE STORE VERSION MANIFEST | resolve STORE VERSION MANIFEST")
		return 2
	}
	if err != nil {
		fmt.Fprintf(stderr, "dist: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, path)
	return 0
}
