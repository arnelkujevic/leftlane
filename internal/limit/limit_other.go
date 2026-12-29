//go:build !unix

package limit

import (
	"fmt"
	"os"
)

func Run(requestedSeconds int, args []string, opts Options) int {
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	fmt.Fprintln(stderr, "limit: process-group timeouts are only supported on Unix platforms (use WSL2 on Windows)")
	return 2
}
