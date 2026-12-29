//go:build !unix

package verify

import (
	"fmt"
	"os"
)

// Run is only supported on Unix platforms (use WSL2 on Windows).
func Run(opts Options) int {
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	fmt.Fprintln(stderr, "verify: only supported on Unix platforms (use WSL2 on Windows)")
	return 2
}
