package cli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/arnelkujevic/leftlane/internal/check"
	"github.com/arnelkujevic/leftlane/internal/hooks"
	"github.com/arnelkujevic/leftlane/internal/limit"
	"github.com/arnelkujevic/leftlane/internal/settings"
	"github.com/arnelkujevic/leftlane/internal/snapshot"
	"github.com/arnelkujevic/leftlane/internal/verify"
)

// Version matches the repository VERSION file.
var Version = "0.5.0-rc.1"

const usage = "usage: leftlane <version|help|dist|setup|update|release build|pin|--dry-run|policy --check|goals [dir]|check [source-id]|try|stop|pre-push [remote]|hook <stop|pre-push [remote]>|snapshot --kit DIR [--print] PROJECT|verify --kit DIR [--team] [--tool TOOL] PROJECT [patch ...]|ticket <pack-comments|pending-question|fit-body|match-paths> [flags]|runner <preflight|has-important|important-findings|runs> [arg]|publication <lock|reconcile> [flags]|upkeep <prioritize-prs|split-parse> [flags]|land <PR ...>|quality <exec-command|file-size|deadcode|protect BASE_DIR>|limit <seconds> <command> [argument ...]>\n"

// Run executes the Leftlane CLI with args, writing output to stdout/stderr.
// It returns 0 on success, 1 on runtime/missing-proof failure, and 2 on invalid usage, with no side effects on usage errors.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	var config settings.Config
	if commandNeedsSettings(args) {
		var err error
		config, err = settings.LoadCommitted(".")
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "settings: %v\n", err)
			return 1
		}
	}
	switch args[0] {
	case "version", "-v", "--version":
		if len(args) != 1 {
			fmt.Fprintf(stderr, "version takes no arguments\n%s", usage)
			return 2
		}
		fmt.Fprintf(stdout, "%s\n", Version)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "stop":
		if len(args) != 1 {
			fmt.Fprintf(stderr, "stop takes no arguments\n%s", usage)
			return 2
		}
		return hooks.RunStop(hooks.StopOptions{Settings: config, Stdin: os.Stdin, Stdout: stdout, Stderr: stderr})
	case "pre-push":
		if len(args) > 2 {
			fmt.Fprintf(stderr, "pre-push accepts at most one remote\n%s", usage)
			return 2
		}
		remote := "origin"
		if len(args) == 2 {
			remote = args[1]
		}
		return hooks.RunPrePush(hooks.PrePushOptions{Remote: remote, Settings: config, Stdin: os.Stdin, Stderr: stderr})
	case "hook":
		if len(args) < 2 {
			_, _ = fmt.Fprint(stderr, usage)
			return 2
		}
		switch args[1] {
		case "stop":
			if len(args) != 2 {
				_, _ = fmt.Fprintf(stderr, "hook stop takes no arguments\n%s", usage)
				return 2
			}
			return hooks.RunStop(hooks.StopOptions{Settings: config, Stdin: os.Stdin, Stdout: stdout, Stderr: stderr})
		case "pre-push":
			if len(args) > 3 {
				_, _ = fmt.Fprintf(stderr, "hook pre-push accepts at most one remote\n%s", usage)
				return 2
			}
			remote := "origin"
			if len(args) == 3 {
				remote = args[2]
			}
			return hooks.RunPrePush(hooks.PrePushOptions{Remote: remote, Settings: config, Stdin: os.Stdin, Stderr: stderr})
		default:
			_, _ = fmt.Fprintf(stderr, "unknown hook: %s\n%s", args[1], usage)
			return 2
		}
	case "check":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "run sh scripts/check.sh from the kit")
			return 2
		}
		if err := check.Run(args[1], config, stdout); err != nil {
			fmt.Fprintf(stderr, "check: %v\n", err)
			return 1
		}
		return 0
	case "quality":
		return runQuality(args[1:], stdout, stderr)
	case "setup", "update":
		return runInstall(args, stdout, stderr)
	case "dist":
		return runDist(args[1:], stdout, stderr)
	case "policy":
		if len(args) != 2 || args[1] != "--check" {
			fmt.Fprint(stderr, usage)
			return 2
		}
		if _, err := settings.Load("."); err != nil {
			_, _ = fmt.Fprintf(stderr, "settings: %v\n", err)
			return 1
		}
		return 0
	case "goals":
		if len(args) > 2 {
			fmt.Fprintf(stderr, "goals accepts at most one directory\n%s", usage)
			return 2
		}
		dir := "."
		if len(args) == 2 {
			dir = args[1]
		}
		return runGoals(dir, stdout, stderr)
	case "snapshot":
		return runSnapshot(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	case "ticket":
		return runTicket(args[1:], stdout, stderr)
	case "runner":
		return runRunner(args[1:], stdout, stderr)
	case "publication":
		return runPublication(args[1:], stdout, stderr)
	case "upkeep":
		return runUpkeep(args[1:], stdout, stderr)
	case "land":
		return runLand(args[1:], stdout, stderr)
	case "release":
		return runRelease(args[1:], stdout, stderr)
	case "limit":
		if len(args) < 3 {
			fmt.Fprintf(stderr, "limit requires seconds and a command\n%s", usage)
			return 2
		}
		secs, err := limit.ParseSeconds(args[1])
		if err != nil {
			fmt.Fprintf(stderr, "%v\n%s", err, usage)
			return 2
		}
		return limit.Run(secs, args[2:], limit.Options{Stdin: os.Stdin, Stdout: stdout, Stderr: stderr})
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n%s", args[0], usage)
		return 2
	}
}

func commandNeedsSettings(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "stop", "pre-push", "check":
		return true
	case "land":
		return len(args) > 1 && args[1] != "validate"
	case "hook":
		return len(args) > 1 && (args[1] == "stop" || args[1] == "pre-push")
	default:
		return false
	}
}

func runSnapshot(args []string, stdout, stderr io.Writer) int {
	var kit, proj string
	printOnly := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--print":
			printOnly = true
		case a == "--kit":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "snapshot: --kit requires a directory\n%s", usage)
				return 2
			}
			i++
			kit = args[i]
		case len(a) > 6 && a[:6] == "--kit=":
			kit = a[6:]
		case len(a) > 0 && a[0] == '-':
			fmt.Fprintf(stderr, "snapshot: unknown flag %s\n%s", a, usage)
			return 2
		case proj == "":
			proj = a
		default:
			fmt.Fprintf(stderr, "snapshot: unexpected argument %s\n%s", a, usage)
			return 2
		}
	}
	if kit == "" || proj == "" {
		fmt.Fprintf(stderr, "snapshot: --kit DIR and PROJECT are required\n%s", usage)
		return 2
	}
	if printOnly {
		b, err := snapshot.Build(kit, proj)
		if err != nil {
			fmt.Fprintf(stderr, "snapshot: %v\n", err)
			var uerr *snapshot.UsageError
			if errors.As(err, &uerr) {
				return 2
			}
			return 1
		}
		_, _ = stdout.Write(b)
		return 0
	}
	if err := snapshot.Write(kit, proj); err != nil {
		fmt.Fprintf(stderr, "snapshot: %v\n", err)
		var uerr *snapshot.UsageError
		if errors.As(err, &uerr) {
			return 2
		}
		return 1
	}
	return 0
}

func runVerify(args []string, stdout, stderr io.Writer) int {
	var opts verify.Options
	opts.Stdout = stdout
	opts.Stderr = stderr
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--team":
			opts.Team = true
		case a == "--tool":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "verify: --tool requires a program name\n%s", usage)
				return 2
			}
			i++
			opts.Tool = args[i]
		case len(a) > 7 && a[:7] == "--tool=":
			opts.Tool = a[7:]
		case a == "--kit":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "verify: --kit requires a directory\n%s", usage)
				return 2
			}
			i++
			opts.KitDir = args[i]
		case len(a) > 6 && a[:6] == "--kit=":
			opts.KitDir = a[6:]
		case a == "--":
			for j := i + 1; j < len(args); j++ {
				if opts.ProjectDir == "" {
					opts.ProjectDir = args[j]
				} else {
					opts.Patches = append(opts.Patches, args[j])
				}
			}
			i = len(args)
		case len(a) > 0 && a[0] == '-':
			fmt.Fprintf(stderr, "verify: unknown flag %s\n%s", a, usage)
			return 2
		case opts.ProjectDir == "":
			opts.ProjectDir = a
		default:
			opts.Patches = append(opts.Patches, a)
		}
	}
	if opts.KitDir == "" || opts.ProjectDir == "" {
		fmt.Fprintf(stderr, "verify: --kit DIR and PROJECT are required\n%s", usage)
		return 2
	}
	if opts.Team && (opts.Tool != "" || len(opts.Patches) > 0) {
		fmt.Fprintf(stderr, "verify: --team cannot be combined with --tool or patches\n%s", usage)
		return 2
	}
	return verify.Run(opts)
}
