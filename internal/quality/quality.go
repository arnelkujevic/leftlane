package quality

import (
	"fmt"
	"io"
)

// Run executes one of the source quality checks used by CI.
func Run(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("quality requires a check name")
	}
	switch args[0] {
	case "exec-command":
		if len(args) != 1 {
			return fmt.Errorf("quality exec-command takes no arguments")
		}
		return CheckExecCommands(stdin, ".", stdout)
	case "file-size":
		if len(args) != 1 {
			return fmt.Errorf("quality file-size takes no arguments")
		}
		return CheckFileSizes(stdin, ".", stdout)
	case "deadcode":
		if len(args) != 1 {
			return fmt.Errorf("quality deadcode takes no arguments")
		}
		return CheckDeadcode(stdin, ".", stdout)
	case "protect":
		if len(args) != 2 {
			return fmt.Errorf("quality protect requires a base directory")
		}
		return CheckProtected(args[1], ".", stdout)
	default:
		return fmt.Errorf("unknown quality check %q", args[0])
	}
}
