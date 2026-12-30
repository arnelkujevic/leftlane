package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/arnelkujevic/leftlane/internal/quality"
)

func runQuality(args []string, stdout, stderr io.Writer) int {
	if err := quality.Run(args, os.Stdin, stdout); err != nil {
		if _, writeErr := fmt.Fprintf(stderr, "quality: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}
