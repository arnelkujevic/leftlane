package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnelkujevic/leftlane/internal/install"
	"github.com/arnelkujevic/leftlane/internal/snapshot"
)

func runInstall(args []string, out, stderr io.Writer) int {
	undo := args[0] == "update" && len(args) > 1 && args[1] == "--undo"
	rest := args[1:]
	if undo {
		rest = rest[1:]
	}
	if len(rest) != 3 || rest[0] != "--kit" || rest[1] == "" || rest[2] == "" {
		fmt.Fprintln(stderr, "usage: leftlane setup|update [--undo] --kit KIT PROJECT")
		return 2
	}
	kit, project := rest[1], rest[2]
	version, err := os.ReadFile(filepath.Join(kit, "VERSION"))
	if err == nil && strings.TrimSpace(string(version)) != Version {
		err = fmt.Errorf("kit version mismatch, select the CLI for %s", kit)
	}
	if err == nil {
		if args[0] == "setup" {
			err = install.Setup(kit, project)
		} else {
			err = install.Update(kit, project, undo, out)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", args[0], err)
		var usageErr *snapshot.UsageError
		if errors.As(err, &usageErr) {
			return 2
		}
		return 1
	}
	return 0
}
