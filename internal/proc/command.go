// Package proc is the process execution boundary for Leftlane.
package proc

import "os/exec"

// Command creates a process command.
func Command(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}
