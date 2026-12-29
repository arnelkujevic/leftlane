package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/arnelkujevic/leftlane/internal/ticket"
)

func runTicket(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: leftlane ticket <pack-comments|pending-question|fit-body|match-paths> [flags]")
		return 2
	}
	switch args[0] {
	case "pending-question":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "ticket pending-question takes no arguments")
			return 2
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		pending, err := ticket.HasPendingQuestion(data)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		if pending {
			return 3
		}
		return 0

	case "pack-comments":
		var budget, issue int
		var role string
		hasBudget := false
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "--budget":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "ticket pack-comments: --budget requires a non-negative integer")
					return 2
				}
				i++
				n, err := strconv.Atoi(args[i])
				if err != nil || n < 0 {
					fmt.Fprintln(stderr, "ticket pack-comments: --budget requires a non-negative integer")
					return 2
				}
				budget = n
				hasBudget = true
			case "--issue":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "ticket pack-comments: --issue requires an integer")
					return 2
				}
				i++
				n, err := strconv.Atoi(args[i])
				if err != nil {
					fmt.Fprintln(stderr, "ticket pack-comments: --issue requires an integer")
					return 2
				}
				issue = n
			case "--role":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "ticket pack-comments: --role requires a value")
					return 2
				}
				i++
				role = args[i]
			default:
				fmt.Fprintf(stderr, "ticket pack-comments: unknown flag %s\n", args[i])
				return 2
			}
		}
		if !hasBudget || role == "" {
			fmt.Fprintln(stderr, "usage: leftlane ticket pack-comments --budget N --issue N --role ROLE")
			return 2
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		out, err := ticket.PackComments(data, budget, issue, role)
		if err != nil {
			var tl *ticket.TooLongError
			if errors.As(err, &tl) {
				fmt.Fprintln(stderr, tl.Msg)
				return 3
			}
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		_, _ = io.WriteString(stdout, out)
		return 0

	case "fit-body":
		var budget, issue int
		hasBudget := false
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "--budget":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "ticket fit-body: --budget requires a non-negative integer")
					return 2
				}
				i++
				n, err := strconv.Atoi(args[i])
				if err != nil || n < 0 {
					fmt.Fprintln(stderr, "ticket fit-body: --budget requires a non-negative integer")
					return 2
				}
				budget = n
				hasBudget = true
			case "--issue":
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "ticket fit-body: --issue requires an integer")
					return 2
				}
				i++
				n, err := strconv.Atoi(args[i])
				if err != nil {
					fmt.Fprintln(stderr, "ticket fit-body: --issue requires an integer")
					return 2
				}
				issue = n
			default:
				fmt.Fprintf(stderr, "ticket fit-body: unknown flag %s\n", args[i])
				return 2
			}
		}
		if !hasBudget {
			fmt.Fprintln(stderr, "usage: leftlane ticket fit-body --budget N --issue N")
			return 2
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		out, err := ticket.FitIssueBody(data, budget, issue)
		if err != nil {
			var tl *ticket.TooLongError
			if errors.As(err, &tl) {
				fmt.Fprintln(stderr, tl.Msg)
				return 3
			}
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		_, _ = stdout.Write(out)
		return 0

	case "match-paths":
		var bodyFile string
		for i := 1; i < len(args); i++ {
			if args[i] == "--body" && i+1 < len(args) {
				i++
				bodyFile = args[i]
			} else {
				fmt.Fprintf(stderr, "ticket match-paths: unknown flag %s\n", args[i])
				return 2
			}
		}
		if bodyFile == "" {
			fmt.Fprintln(stderr, "usage: leftlane ticket match-paths --body FILE")
			return 2
		}
		body, err := os.ReadFile(bodyFile)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		diffData, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		hits, err := ticket.ParseChangedPathsFromDiff(body, diffData)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 2
		}
		_, _ = io.WriteString(stdout, ticket.FormatMatchedPaths(hits))
		return 0

	default:
		fmt.Fprintf(stderr, "ticket: unknown subcommand %s\n", args[0])
		return 2
	}
}
