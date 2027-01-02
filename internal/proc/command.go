// Package proc is the process execution boundary for Leftlane.
package proc

import (
	"context"
	"os/exec"
)

// Command creates a process command.
func Command(name string, args ...string) *exec.Cmd {
	return CommandContext(context.Background(), name, args...)
}

// CommandContext creates a process command bound to ctx.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}
